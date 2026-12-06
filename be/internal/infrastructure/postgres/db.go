package postgres

import (
	"database/sql"
	"fmt"
	"log"
	"time"

	_ "github.com/lib/pq"
)

func Open(dsn string, maxOpen int) (*sql.DB, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}

	if maxOpen <= 0 {
		maxOpen = 25
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxOpen / 2)
	db.SetConnMaxLifetime(5 * time.Minute)

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	log.Println("[PostgreSQL] Kết nối Database thành công!")

	// Tự động khởi tạo schema
	if err := initSchema(db); err != nil {
		return nil, fmt.Errorf("init schema: %w", err)
	}

	return db, nil
}

func initSchema(db *sql.DB) error {
	query := `
	CREATE TABLE IF NOT EXISTS devices (
		id VARCHAR(64) PRIMARY KEY,
		online BOOLEAN DEFAULT false,
		ip VARCHAR(45) DEFAULT '',
		state VARCHAR(32) DEFAULT 'IDLE',
		last_seen TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
		rssi INT DEFAULT 0,
		uptime BIGINT DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS measurements (
		id VARCHAR(64) PRIMARY KEY,
		device_id VARCHAR(64) NOT NULL,
		timestamp BIGINT NOT NULL,
		status VARCHAR(32) NOT NULL,
		duration_ms BIGINT DEFAULT 0,
		sensors TEXT[] DEFAULT '{}',
		temperature DOUBLE PRECISION,
		ph DOUBLE PRECISION,
		turbidity DOUBLE PRECISION,
		tds DOUBLE PRECISION,
		ph_adc INT,
		ph_voltage DOUBLE PRECISION,
		tds_adc INT,
		tds_voltage DOUBLE PRECISION,
		turbidity_adc INT,
		turbidity_voltage DOUBLE PRECISION,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_measurements_device_created ON measurements (device_id, created_at DESC);

	CREATE TABLE IF NOT EXISTS device_calibration (
		device_id VARCHAR(64) PRIMARY KEY,
		ph_neutral_v DOUBLE PRECISION NOT NULL DEFAULT 2.50,
		ph_slope DOUBLE PRECISION NOT NULL DEFAULT 0.18,
		tds_temp_c DOUBLE PRECISION NOT NULL DEFAULT 25.0,
		tds_ref_v DOUBLE PRECISION NOT NULL DEFAULT 0,
		tds_ref_ppm DOUBLE PRECISION NOT NULL DEFAULT 0,
		tds_max_ppm DOUBLE PRECISION NOT NULL DEFAULT 2000.0,
		turb_v_clear DOUBLE PRECISION NOT NULL DEFAULT 2.15,
		turb_v_dirty DOUBLE PRECISION NOT NULL DEFAULT 1.00,
		turb_ntu_max DOUBLE PRECISION NOT NULL DEFAULT 1000.0,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS sampling_events (
		id VARCHAR(64) PRIMARY KEY,
		device_id VARCHAR(64) NOT NULL,
		stage VARCHAR(32) NOT NULL,
		state VARCHAR(32) NOT NULL,
		message TEXT NOT NULL,
		created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_events_device_created ON sampling_events (device_id, created_at DESC);

	CREATE TABLE IF NOT EXISTS pond_config (
		id VARCHAR(32) PRIMARY KEY,
		species VARCHAR(64) NOT NULL DEFAULT 'ca_chinh',
		volume_l DOUBLE PRECISION NOT NULL DEFAULT 9000,
		has_filter BOOLEAN NOT NULL DEFAULT false,
		temp_min DOUBLE PRECISION NOT NULL DEFAULT 26,
		temp_max DOUBLE PRECISION NOT NULL DEFAULT 32,
		ph_min DOUBLE PRECISION NOT NULL DEFAULT 7.0,
		ph_max DOUBLE PRECISION NOT NULL DEFAULT 8.5,
		turbidity_warn DOUBLE PRECISION NOT NULL DEFAULT 25,
		turbidity_max DOUBLE PRECISION NOT NULL DEFAULT 50,
		tds_min DOUBLE PRECISION NOT NULL DEFAULT 100,
		tds_max DOUBLE PRECISION NOT NULL DEFAULT 800,
		updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
	);

	INSERT INTO pond_config (id, species, volume_l, has_filter,
		temp_min, temp_max, ph_min, ph_max,
		turbidity_warn, turbidity_max, tds_min, tds_max)
	VALUES ('default', 'ca_chinh', 9000, false, 26, 32, 7.0, 8.5, 25, 50, 100, 800)
	ON CONFLICT (id) DO NOTHING;
	`
	_, err := db.Exec(query)
	if err != nil {
		return err
	}

	migrations := []string{
		`ALTER TABLE measurements ADD COLUMN IF NOT EXISTS ph_adc INT`,
		`ALTER TABLE measurements ADD COLUMN IF NOT EXISTS ph_voltage DOUBLE PRECISION`,
		`ALTER TABLE measurements ADD COLUMN IF NOT EXISTS tds_adc INT`,
		`ALTER TABLE measurements ADD COLUMN IF NOT EXISTS tds_voltage DOUBLE PRECISION`,
		`ALTER TABLE measurements ADD COLUMN IF NOT EXISTS turbidity_adc INT`,
		`ALTER TABLE measurements ADD COLUMN IF NOT EXISTS turbidity_voltage DOUBLE PRECISION`,
		`ALTER TABLE device_calibration ADD COLUMN IF NOT EXISTS tds_ref_v DOUBLE PRECISION NOT NULL DEFAULT 0`,
		`ALTER TABLE device_calibration ADD COLUMN IF NOT EXISTS tds_ref_ppm DOUBLE PRECISION NOT NULL DEFAULT 0`,
		`ALTER TABLE device_calibration ADD COLUMN IF NOT EXISTS tds_max_ppm DOUBLE PRECISION NOT NULL DEFAULT 2000.0`,
		`CREATE TABLE IF NOT EXISTS kit_readings (
			id VARCHAR(64) PRIMARY KEY,
			device_id VARCHAR(64) NOT NULL,
			do_mg_l DOUBLE PRECISION,
			tan_mg_l DOUBLE PRECISION,
			nh3_free_mg_l DOUBLE PRECISION,
			ph_used DOUBLE PRECISION,
			temp_used DOUBLE PRECISION,
			source VARCHAR(32) NOT NULL DEFAULT 'kit',
			measured_at TIMESTAMPTZ NOT NULL,
			created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_kit_readings_device_measured ON kit_readings (device_id, measured_at DESC)`,
		`ALTER TABLE kit_readings ADD COLUMN IF NOT EXISTS no2_mg_l DOUBLE PRECISION`,
		`ALTER TABLE kit_readings ADD COLUMN IF NOT EXISTS no3_mg_l DOUBLE PRECISION`,
		`ALTER TABLE kit_readings ADD COLUMN IF NOT EXISTS kh_dkh DOUBLE PRECISION`,
		`ALTER TABLE pond_config ADD COLUMN IF NOT EXISTS system_type VARCHAR(16) NOT NULL DEFAULT 'pond'`,
		`ALTER TABLE measurements ADD COLUMN IF NOT EXISTS ph_raw DOUBLE PRECISION`,
		`ALTER TABLE measurements ADD COLUMN IF NOT EXISTS ph_temp DOUBLE PRECISION`,
		`ALTER TABLE device_calibration ADD COLUMN IF NOT EXISTS ph_gain DOUBLE PRECISION NOT NULL DEFAULT 1`,
		`ALTER TABLE device_calibration ADD COLUMN IF NOT EXISTS ph_offset DOUBLE PRECISION NOT NULL DEFAULT 0`,
		`CREATE TABLE IF NOT EXISTS measure_schedule (
			device_id VARCHAR(64) PRIMARY KEY,
			auto_enabled BOOLEAN NOT NULL DEFAULT false,
			temp_interval INT NOT NULL DEFAULT 1800,
			ph_interval INT NOT NULL DEFAULT 1800,
			turb_interval INT NOT NULL DEFAULT -1,
			tds_interval INT NOT NULL DEFAULT 3600,
			updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
		)`,
		`ALTER TABLE measure_schedule ADD COLUMN IF NOT EXISTS fill_max_s INT NOT NULL DEFAULT 120`,
		`ALTER TABLE measure_schedule ADD COLUMN IF NOT EXISTS drain_s INT NOT NULL DEFAULT 120`,
		`ALTER TABLE measure_schedule ADD COLUMN IF NOT EXISTS settle_s INT NOT NULL DEFAULT 45`,
		`ALTER TABLE measurements ADD COLUMN IF NOT EXISTS do_mg_l DOUBLE PRECISION`,
		`ALTER TABLE measurements ADD COLUMN IF NOT EXISTS do_saturation_pct DOUBLE PRECISION`,
		`ALTER TABLE measurements ADD COLUMN IF NOT EXISTS do_temp_c DOUBLE PRECISION`,
		`ALTER TABLE measure_schedule ADD COLUMN IF NOT EXISTS do_interval INT NOT NULL DEFAULT 1800`,
	}
	for _, m := range migrations {
		if _, err := db.Exec(m); err != nil {
			return err
		}
	}

	log.Println("[PostgreSQL] Đã khởi tạo bảng và index thành công!")
	return nil
}
