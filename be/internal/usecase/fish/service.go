package fishuc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/nhuhuynh/iot-fish/internal/domain/fish"
	"github.com/nhuhuynh/iot-fish/internal/pkg/advice"
	"github.com/nhuhuynh/iot-fish/internal/pkg/calibrate"
)

type ScheduleRegistrar interface {
	EnsureDevice(deviceID string)
}

type Service struct {
	repo       fish.MeasurementRepository
	eventRepo  fish.EventRepository
	devRepo    fish.DeviceRepository
	calRepo    fish.CalibrationRepository
	pub        fish.CommandPublisher
	hub        fish.EventHub
	sched      ScheduleRegistrar
	narrator   advice.Narrator
	pondRepo   fish.PondConfigRepository
	kitRepo    fish.KitReadingRepository
	jobMu      sync.Mutex
	jobRunning bool
	jobPond    string
	waterWait  chan waterSig
	sensorWait chan sensorSig
}

func NewService(
	repo fish.MeasurementRepository,
	eventRepo fish.EventRepository,
	devRepo fish.DeviceRepository,
	calRepo fish.CalibrationRepository,
	pub fish.CommandPublisher,
	hub fish.EventHub,
) *Service {
	s := &Service{
		repo:      repo,
		eventRepo: eventRepo,
		devRepo:   devRepo,
		calRepo:   calRepo,
		pub:       pub,
		hub:       hub,
	}
	if p, ok := calRepo.(fish.PondConfigRepository); ok {
		s.pondRepo = p
	} else if p, ok := repo.(fish.PondConfigRepository); ok {
		s.pondRepo = p
	}
	if k, ok := repo.(fish.KitReadingRepository); ok {
		s.kitRepo = k
	} else if k, ok := calRepo.(fish.KitReadingRepository); ok {
		s.kitRepo = k
	}
	return s
}

func (s *Service) SetScheduleRegistrar(sched ScheduleRegistrar) {
	s.sched = sched
}

func (s *Service) SetNarrator(n advice.Narrator) {
	s.narrator = n
}

// 1. Bắt đầu một lượt đo tự động: xả, bơm tới khi phao đầy, chờ ổn định, đo; đo xong giữ nước.
func (s *Service) TriggerMeasurement(ctx context.Context, deviceID string, sensors []string, timing fish.CycleTiming) error {
	if len(sensors) == 0 {
		sensors = []string{"all"}
	}
	s.jobMu.Lock()
	if s.jobRunning {
		s.jobMu.Unlock()
		return fmt.Errorf("đang đo, chưa nhận thêm việc")
	}
	s.jobRunning = true
	s.jobPond = deviceID
	s.jobMu.Unlock()
	log.Printf("[Usecase] Bắt đầu đo tự động [%s]: xả %ds, bơm tối đa %ds, chờ %ds, đo %v",
		deviceID, timing.DrainS, timing.FillMaxS, timing.SettleS, sensors)
	go s.runMeasure(sensors, timing)
	return nil
}

func (s *Service) JobRunning() bool {
	s.jobMu.Lock()
	defer s.jobMu.Unlock()
	return s.jobRunning
}

// 1b. Đo ngay từ dashboard: backend bật nguồn, chờ, đọc, tắt từng sensor; không bơm hay xả.
func (s *Service) MeasureNow(ctx context.Context, sensors []string) error {
	_ = ctx
	if len(sensors) == 0 {
		sensors = []string{"all"}
	}
	if len(normalizeSensors(sensors)) == 0 {
		return fmt.Errorf("không có chỉ số đo được hỗ trợ: %v", sensors)
	}
	s.jobMu.Lock()
	if s.jobRunning {
		s.jobMu.Unlock()
		return ErrJobRunning
	}
	s.jobRunning = true
	s.jobPond = sensorDeviceID
	s.jobMu.Unlock()
	log.Printf("[Usecase] Đo ngay: %v", sensors)
	go s.runManualMeasure(sensors)
	return nil
}

// 2. Điều khiển bơm nạp / xả thủ công. Nạp dừng khi phao đầy hoặc hết duration; xả chạy đủ duration.
// duration 0 = mặc định 60 giây của firmware. Đang có lượt đo thì chỉ cho tắt bơm.
func (s *Service) SetPump(ctx context.Context, deviceID string, target string, state bool, duration int) error {
	_ = deviceID
	t := strings.ToLower(strings.TrimSpace(target))
	if t != "inlet" && t != "drain" {
		return fmt.Errorf("pump target must be \"inlet\" or \"drain\", got %q", target)
	}
	if state && s.JobRunning() {
		return ErrJobRunning
	}
	if duration < 0 {
		duration = 0
	}
	if duration > fish.MaxPumpS {
		duration = fish.MaxPumpS
	}
	log.Printf("[Usecase] Điều khiển bơm [%s] gửi water: state=%v duration=%ds", t, state, duration)
	return s.pub.PublishPump(ctx, waterDeviceID, t, state, duration)
}

var ErrJobRunning = errors.New("đang có lượt đo, chờ xong rồi bấm lại")

func (s *Service) CalibrateDO(ctx context.Context, deviceID, point string) error {
	point = strings.ToLower(strings.TrimSpace(point))
	if point != "sat100" && point != "zero" {
		return fmt.Errorf("point must be \"sat100\" or \"zero\"")
	}
	id := strings.TrimSpace(deviceID)
	if id == "" {
		id = "ph"
	}
	return s.pub.PublishDOCalibrate(ctx, id, point)
}

func (s *Service) ClearQueue(ctx context.Context, deviceID string) error {
	_ = deviceID
	log.Printf("[Usecase] Xóa hàng đợi trên water")
	return s.pub.PublishClearQueue(ctx, waterDeviceID)
}

type rawReading struct {
	ADC         int     `json:"adc"`
	Voltage     float64 `json:"voltage"`
	SampleCount int     `json:"sample_count"`
}

// 3. Xử lý nhận dữ liệu cảm biến đo xong từ MQTT
func (s *Service) HandleSensorData(ctx context.Context, deviceID string, payload []byte) error {
	log.Printf("[Usecase] Nhận sensor_data từ [%s]: %s", deviceID, string(payload))
	var body struct {
		DeviceID   string   `json:"device_id"`
		Timestamp  int64    `json:"timestamp"`
		Status     string   `json:"status"`
		DurationMs int64    `json:"duration_ms"`
		Sensors    []string `json:"sensors_measured"`
		Raw        struct {
			PH        *rawReading `json:"ph"`
			TDS       *rawReading `json:"tds"`
			Turbidity *rawReading `json:"turbidity"`
			TempC     *float64    `json:"temp_c"` // nhiệt độ trong cảm biến pH RS485
		} `json:"raw"`
		Data struct {
			Temperature     *float64 `json:"temperature"`
			PH              *float64 `json:"ph"`
			Turbidity       *float64 `json:"turbidity"`
			TDS             *float64 `json:"tds"`
			DOMgL           *float64 `json:"do_mg_l"`
			DOSaturationPct *float64 `json:"do_saturation_pct"`
			DOTempC         *float64 `json:"do_temp_c"`
		} `json:"data"`
	}

	if err := json.Unmarshal(payload, &body); err != nil {
		return fmt.Errorf("unmarshal sensor data: %w", err)
	}

	if body.DeviceID == "" {
		body.DeviceID = deviceID
	}
	s.noteSensor(deviceID, body.DeviceID, sensorSig{Stage: "data", Names: body.Sensors})

	m := &fish.Measurement{
		ID:         uuid.New().String(),
		DeviceID:   body.DeviceID,
		Timestamp:  body.Timestamp,
		Status:     body.Status,
		DurationMs: body.DurationMs,
		Sensors:    body.Sensors,
		CreatedAt:  time.Now(),
	}

	hasRaw := body.Raw.PH != nil || body.Raw.TDS != nil || body.Raw.Turbidity != nil
	if hasRaw {
		cal, err := s.getCalibration(ctx, body.DeviceID)
		if err != nil {
			return err
		}
		if body.Raw.TempC != nil {
			// Bù nhiệt TDS theo nhiệt độ đo thật của cảm biến pH thay vì tds_temp_c cố định.
			measured := *cal
			measured.TDSTempC = *body.Raw.TempC
			cal = &measured
		}
		s.applyRawReadings(m, body.Raw.PH, body.Raw.TDS, body.Raw.Turbidity, cal)
	} else {
		m.Temperature = body.Data.Temperature
		m.PH = body.Data.PH
		m.Turbidity = body.Data.Turbidity
		m.TDS = body.Data.TDS
	}
	if body.DeviceID == phDeviceID && m.PH != nil {
		cal, err := s.getCalibration(ctx, phDeviceID)
		if err != nil {
			return err
		}
		raw := *m.PH
		ph := calibrate.CorrectPH(raw, cal.PHGain, cal.PHOffset)
		m.PHRaw = &raw
		m.PH = &ph
	}
	if body.DeviceID == phDeviceID {
		m.PHTemp = body.Raw.TempC
		m.DOMgL = body.Data.DOMgL
		m.DOSaturationPct = body.Data.DOSaturationPct
		m.DOTempC = body.Data.DOTempC
	}

	if err := s.repo.SaveMeasurement(ctx, m); err != nil {
		return fmt.Errorf("save measurement: %w", err)
	}

	s.updateDeviceSeen(ctx, body.DeviceID, "IDLE")
	if s.hub != nil {
		s.hub.Broadcast("sensor_data", m)
	}
	log.Printf("[Usecase] Đã lưu và broadcast kết quả đo từ [%s]", body.DeviceID)
	return nil
}

func (s *Service) getCalibration(ctx context.Context, deviceID string) (*fish.DeviceCalibration, error) {
	if s.calRepo == nil {
		return fish.DefaultCalibration(deviceID), nil
	}
	cal, err := s.calRepo.GetCalibration(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if cal == nil {
		return fish.DefaultCalibration(deviceID), nil
	}
	return cal, nil
}

func (s *Service) applyRawReadings(
	m *fish.Measurement,
	phRaw, tdsRaw, turbRaw *rawReading,
	cal *fish.DeviceCalibration,
) {
	if phRaw != nil {
		m.PHAdc = &phRaw.ADC
		m.PHVoltage = &phRaw.Voltage
		ph := calibrate.CalcPH(phRaw.Voltage, cal.PHNeutralV, cal.PHSlope)
		m.PH = &ph
	}
	if tdsRaw != nil {
		m.TDSAdc = &tdsRaw.ADC
		m.TDSVoltage = &tdsRaw.Voltage
		tds := calibrate.CalcTDS(tdsRaw.Voltage, cal.TDSTempC, cal.TDSRefV, cal.TDSRefPPM, cal.TDSMaxPPM)
		m.TDS = &tds
	}
	if turbRaw != nil {
		m.TurbidityAdc = &turbRaw.ADC
		m.TurbidityVoltage = &turbRaw.Voltage
		ntu := calibrate.CalcTurbidity(turbRaw.Voltage, cal.TurbVClear, cal.TurbVDirty, cal.TurbNTUMax)
		m.Turbidity = &ntu
	}
}

func (s *Service) GetCalibration(ctx context.Context, deviceID string) (*fish.DeviceCalibration, error) {
	return s.getCalibration(ctx, deviceID)
}

func (s *Service) UpdateCalibration(ctx context.Context, cal *fish.DeviceCalibration) error {
	if cal.DeviceID == "" {
		return fmt.Errorf("device_id required")
	}
	if s.calRepo == nil {
		return fmt.Errorf("calibration storage not configured")
	}
	cal.UpdatedAt = time.Now()
	if err := s.calRepo.SaveCalibration(ctx, cal); err != nil {
		return err
	}
	if s.hub != nil {
		s.hub.Broadcast("calibration_updated", cal)
	}
	return nil
}

// 4. Xử lý nhận sự kiện tiến trình (Event Stream) từ MQTT
func (s *Service) HandleEvent(ctx context.Context, deviceID string, payload []byte) error {
	var body struct {
		DeviceID   string `json:"device_id"`
		Stage      string `json:"stage"`
		State      string `json:"state"`
		Message    string `json:"message"`
		Level      int    `json:"level"`
		InletOn    *bool  `json:"inlet_on"`
		DrainOn    *bool  `json:"drain_on"`
		FloatFull  *bool  `json:"float_full"`
		FloatEmpty *bool  `json:"float_empty"`
		Float      *bool  `json:"float"`
		Sensor     string `json:"sensor"`
		// bool ở sự kiện "power", object ở "power_status".
		Power json.RawMessage `json:"power"`
	}

	if err := json.Unmarshal(payload, &body); err != nil {
		return fmt.Errorf("unmarshal event: %w", err)
	}
	var powerOn bool
	_ = json.Unmarshal(body.Power, &powerOn)

	if body.DeviceID == "" {
		body.DeviceID = deviceID
	}
	if body.FloatFull == nil {
		body.FloatFull = body.Float
	}
	full := body.Level > 0
	if body.Float != nil {
		full = *body.Float
	}

	e := &fish.SamplingEvent{
		ID:         uuid.New().String(),
		DeviceID:   body.DeviceID,
		Stage:      body.Stage,
		State:      body.State,
		Message:    body.Message,
		InletOn:    body.InletOn,
		DrainOn:    body.DrainOn,
		FloatFull:  body.FloatFull,
		FloatEmpty: body.FloatEmpty,
		CreatedAt:  time.Now(),
	}

	if err := s.eventRepo.SaveEvent(ctx, e); err != nil {
		return fmt.Errorf("save event: %w", err)
	}

	// Cập nhật state device
	s.updateDeviceSeen(ctx, body.DeviceID, body.State)

	// Broadcast realtime event qua WebSocket
	if s.hub != nil {
		s.hub.Broadcast("sampling_event", e)
	}
	s.noteWater(deviceID, body.DeviceID, body.Stage, full)
	s.noteSensorEvent(deviceID, body.DeviceID, body.Stage, body.Sensor, powerOn, body.Message)

	return nil
}

// 5. Xử lý trạng thái online/offline từ MQTT
func (s *Service) HandleStatus(ctx context.Context, deviceID string, payload []byte) error {
	var body struct {
		DeviceID string `json:"device_id"`
		Status   string `json:"status"`
		IP       string `json:"ip"`
	}

	online := false
	ip := ""

	if err := json.Unmarshal(payload, &body); err == nil && body.Status != "" {
		online = strings.ToLower(body.Status) == "online"
		ip = body.IP
	} else {
		online = strings.ToLower(strings.TrimSpace(string(payload))) == "online"
	}

	d, _ := s.devRepo.GetDevice(ctx, deviceID)
	if d == nil {
		d = &fish.Device{ID: deviceID}
	}
	d.Online = online
	d.LastSeen = time.Now()
	if ip != "" {
		d.IP = ip
	}

	if err := s.devRepo.UpsertDevice(ctx, d); err != nil {
		return err
	}

	if s.sched != nil {
		s.sched.EnsureDevice(deviceID)
	}

	s.hub.Broadcast("device_status", d)
	log.Printf("[Usecase] Device [%s] status: online=%v", deviceID, online)
	return nil
}

// 6. Xử lý telemetry định kỳ
func (s *Service) HandleTelemetry(ctx context.Context, deviceID string, payload []byte) error {
	var body struct {
		RSSI   int    `json:"rssi"`
		Uptime int64  `json:"uptime"`
		State  string `json:"state"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return err
	}

	d, _ := s.devRepo.GetDevice(ctx, deviceID)
	if d == nil {
		d = &fish.Device{ID: deviceID}
	}
	wasOffline := !d.Online
	d.Online = true
	d.LastSeen = time.Now()
	d.RSSI = body.RSSI
	d.Uptime = body.Uptime
	if body.State != "" {
		d.State = body.State
	}
	if wasOffline {
		log.Printf("[Usecase] Device [%s] status: online=true (telemetry)", deviceID)
	}

	if err := s.devRepo.UpsertDevice(ctx, d); err != nil {
		return err
	}

	if s.sched != nil {
		s.sched.EnsureDevice(deviceID)
	}

	s.hub.Broadcast("device_status", d)
	return nil
}

// 7. Xử lý Serial log từ ESP32 (topic fish/+/log) — chỉ broadcast realtime, không lưu DB
func (s *Service) HandleDeviceLog(ctx context.Context, deviceID string, payload []byte) error {
	var body struct {
		DeviceID string `json:"device_id"`
		UptimeMs int64  `json:"uptime_ms"`
		Msg      string `json:"msg"`
	}

	if err := json.Unmarshal(payload, &body); err != nil {
		// Fallback: payload plain text
		body.Msg = strings.TrimSpace(string(payload))
	}
	if body.DeviceID == "" {
		body.DeviceID = deviceID
	}
	if body.Msg == "" {
		return nil
	}

	entry := map[string]any{
		"device_id":  body.DeviceID,
		"uptime_ms":  body.UptimeMs,
		"msg":        body.Msg,
		"created_at": time.Now(),
	}

	if s.hub != nil {
		s.hub.Broadcast("device_log", entry)
	}
	return nil
}

func (s *Service) updateDeviceSeen(ctx context.Context, deviceID string, state string) {
	d, _ := s.devRepo.GetDevice(ctx, deviceID)
	if d == nil {
		d = &fish.Device{ID: deviceID, Online: true}
	}
	d.LastSeen = time.Now()
	d.Online = true
	if state != "" {
		d.State = state
	}
	_ = s.devRepo.UpsertDevice(ctx, d)
	if s.sched != nil {
		s.sched.EnsureDevice(deviceID)
	}
}

func (s *Service) GetLatest(ctx context.Context, deviceID string) (*fish.Measurement, error) {
	return s.repo.GetLatestMeasurement(ctx, deviceID)
}

func (s *Service) ListHistory(ctx context.Context, deviceID string, limit int) ([]fish.Measurement, error) {
	return s.repo.ListMeasurements(ctx, deviceID, limit)
}

func (s *Service) GetAdvice(ctx context.Context, deviceID string, profile advice.Profile) (*advice.Result, error) {
	if s.narrator == nil {
		return nil, advice.ErrLLMNotConfigured
	}
	since := time.Now().Add(-7 * 24 * time.Hour)
	var history []fish.Measurement
	var err error
	if isPondDevice(deviceID) {
		history, err = s.listPondSince(ctx, since, 4000)
	} else {
		history, err = s.repo.ListMeasurementsSince(ctx, deviceID, since, 4000)
	}
	if err != nil {
		return nil, err
	}
	cfg := s.loadPondConfig(ctx)
	merged := advice.Profile{
		VolumeL:    cfg.VolumeL,
		Species:    cfg.Species,
		HasFilter:  &cfg.HasFilter,
		SystemType: cfg.SystemType,
	}
	if strings.TrimSpace(profile.SystemType) != "" {
		merged.SystemType = fish.NormalizeSystemType(profile.SystemType)
	}
	if profile.VolumeL > 0 {
		merged.VolumeL = profile.VolumeL
	}
	if strings.TrimSpace(profile.Species) != "" {
		merged.Species = profile.Species
	}
	if profile.HasFilter != nil {
		merged.HasFilter = profile.HasFilter
	}
	th := toAdviceThresholds(cfg.Thresholds)
	var kits []fish.KitReading
	if s.kitRepo != nil {
		kits, err = s.kitRepo.ListKitReadingsSince(ctx, deviceID, since, 400)
		if err != nil {
			return nil, err
		}
	}
	res := advice.AnalyzeWithKit(history, kits, merged, &th)
	if err := advice.Enrich(ctx, res, s.narrator); err != nil {
		return nil, err
	}
	return res, nil
}

func (s *Service) SaveKitReading(ctx context.Context, r *fish.KitReading) (*fish.KitReading, error) {
	if s.kitRepo == nil {
		return nil, fmt.Errorf("kit reading storage not configured")
	}
	if r == nil || strings.TrimSpace(r.DeviceID) == "" {
		return nil, fmt.Errorf("missing device id")
	}
	if !r.HasAny() {
		return nil, fmt.Errorf("cần ít nhất một chỉ số: oxy, amonia, nitrite, nitrate hoặc KH")
	}
	checks := []struct {
		v    *float64
		name string
		max  float64
	}{
		{r.DOMGL, "do_mg_l", 20},
		{r.TANMGL, "tan_mg_l", 20},
		{r.NO2MGL, "no2_mg_l", 20},
		{r.NO3MGL, "no3_mg_l", 500},
		{r.KHDKH, "kh_dkh", 30},
	}
	for _, c := range checks {
		if c.v != nil && (*c.v < 0 || *c.v > c.max) {
			return nil, fmt.Errorf("%s phải từ 0–%g", c.name, c.max)
		}
	}
	var latest *fish.Measurement
	var latestErr error
	if isPondDevice(r.DeviceID) {
		latest, latestErr = s.GetPondLatest(ctx)
	} else {
		latest, latestErr = s.repo.GetLatestMeasurement(ctx, r.DeviceID)
	}
	if latestErr == nil && latest != nil {
		r.PHUsed = latest.PH
		r.TempUsed = latest.Temperature
		if latest.WaterTemp != nil {
			r.TempUsed = latest.WaterTemp
		}
	}
	tempC := 25.0
	if r.TempUsed != nil {
		tempC = *r.TempUsed
	}
	phV := 7.0
	if r.PHUsed != nil {
		phV = *r.PHUsed
	}
	if r.TANMGL != nil {
		v := advice.FreeAmmonia(*r.TANMGL, phV, tempC)
		r.NH3FreeMGL = &v
	}
	if r.ID == "" {
		r.ID = uuid.New().String()
	}
	if r.Source == "" {
		r.Source = "kit"
	}
	now := time.Now()
	if r.MeasuredAt.IsZero() {
		r.MeasuredAt = now
	}
	r.CreatedAt = now
	if err := s.kitRepo.SaveKitReading(ctx, r); err != nil {
		return nil, err
	}
	if s.hub != nil {
		s.hub.Broadcast("kit_reading", r)
	}
	return r, nil
}

func (s *Service) ListKitReadings(ctx context.Context, deviceID string, limit int) ([]fish.KitReading, error) {
	if s.kitRepo == nil {
		return []fish.KitReading{}, nil
	}
	return s.kitRepo.ListKitReadings(ctx, deviceID, limit)
}

func (s *Service) GetPondConfig(ctx context.Context) (*fish.PondConfig, error) {
	return s.loadPondConfig(ctx), nil
}

func (s *Service) UpdatePondConfig(ctx context.Context, patch *fish.PondConfig) (*fish.PondConfig, error) {
	if s.pondRepo == nil {
		return nil, fmt.Errorf("pond config storage not configured")
	}
	cur := s.loadPondConfig(ctx)
	if patch == nil {
		return cur, nil
	}
	speciesChanged := false
	if sp := strings.ToLower(strings.TrimSpace(patch.Species)); sp != "" && sp != cur.Species {
		cur.Species = sp
		speciesChanged = true
	}
	if patch.VolumeL > 0 {
		cur.VolumeL = patch.VolumeL
	}
	if patch.VolumeM3 > 0 {
		cur.VolumeL = patch.VolumeM3 * 1000
	}
	cur.HasFilter = patch.HasFilter
	if strings.TrimSpace(patch.SystemType) != "" {
		cur.SystemType = fish.NormalizeSystemType(patch.SystemType)
	}
	if speciesChanged && patch.Thresholds == (fish.WaterThresholds{}) {
		cur.Thresholds = fromAdviceThresholds(advice.ThresholdsFor(cur.Species))
	}
	if patch.Thresholds != (fish.WaterThresholds{}) {
		cur.Thresholds = patch.Thresholds
	}
	cur.UpdatedAt = time.Now()
	cur = cur.Normalize()
	if err := s.pondRepo.SavePondConfig(ctx, cur); err != nil {
		return nil, err
	}
	if s.hub != nil {
		s.hub.Broadcast("pond_config_updated", cur)
	}
	return cur, nil
}

func (s *Service) loadPondConfig(ctx context.Context) *fish.PondConfig {
	if s.pondRepo == nil {
		return fish.DefaultPondConfig()
	}
	c, err := s.pondRepo.GetPondConfig(ctx)
	if err != nil || c == nil {
		return fish.DefaultPondConfig()
	}
	return c.Normalize()
}

func toAdviceThresholds(t fish.WaterThresholds) advice.Thresholds {
	return advice.Thresholds{
		TempMin: t.TempMin, TempMax: t.TempMax,
		PHMin: t.PHMin, PHMax: t.PHMax,
		TurbidityWarn: t.TurbidityWarn, TurbidityMax: t.TurbidityMax,
		TDSMin: t.TDSMin, TDSMax: t.TDSMax,
	}
}

func fromAdviceThresholds(t advice.Thresholds) fish.WaterThresholds {
	return fish.WaterThresholds{
		TempMin: t.TempMin, TempMax: t.TempMax,
		PHMin: t.PHMin, PHMax: t.PHMax,
		TurbidityWarn: t.TurbidityWarn, TurbidityMax: t.TurbidityMax,
		TDSMin: t.TDSMin, TDSMax: t.TDSMax,
	}
}

func (s *Service) ListEvents(ctx context.Context, deviceID string, limit int) ([]fish.SamplingEvent, error) {
	return s.eventRepo.ListEvents(ctx, deviceID, limit)
}

func (s *Service) ListDevices(ctx context.Context) ([]fish.Device, error) {
	return s.devRepo.ListDevices(ctx)
}
