#ifndef PH_MANAGER_H
#define PH_MANAGER_H

#include <Arduino.h>
#include <ArduinoJson.h>

// Cấu hình Modbus RTU, lưu NVS. temp_reg = -1 là không đọc nhiệt độ.
// pH mặc định SN-30030PH-N01-201T (addr 1); DO mặc định SN-3002-LDO-N01-20 (addr 2).
struct ModbusSettings {
    uint8_t addr = 1;
    uint32_t baud = 4800;
    uint8_t fc = 3;
    uint16_t phReg = 0;
    float phScale = 0.01f;
    int32_t tempReg = 1;
    float tempScale = 0.1f;
    int8_t dePin = -1;
    uint8_t doAddr = 2;
};

// Cảm biến pH RS485 cấp điện liên tục; firmware chỉ đọc khi có lệnh.
class PhManager {
public:
    void begin();
    void handle();

    void requestRead(int samples, int intervalMs);
    void requestDo(int samples, int intervalMs);
    void requestRegs(int start, int count, int fc);
    void requestWriteReg(int reg, int value);
    // point: 1 = zero (0%), 2 = sat100 (100% bão hòa). Ghi thanh ghi 0x1010 tới do_addr.
    void requestDoCalibrate(int point);
    void requestScan();
    void applyConfig(JsonDocument &doc);
    void publishConfig();

    bool isBusy() const { return busy; }
    bool lastReadOk() const { return lastOk; }
    float lastPh() const { return lastPhValue; }
    float lastDo() const { return lastDoValue; }
    // Nhiệt độ trong cảm biến pH, dùng bù nhiệt cho TDS. false nếu không cấu hình temp_reg hoặc lỗi Modbus.
    bool readTempC(float &celsius);

private:
    enum Job { JOB_NONE, JOB_READ, JOB_DO, JOB_REGS, JOB_WRITE, JOB_SCAN };

    static const uint8_t RX_PIN = 4;
    static const uint8_t TX_PIN = 5;
    static const int MAX_SAMPLES = 30;
    static const int MAX_REGS = 20;
    static const uint32_t RESPONSE_TIMEOUT_MS = 500;
    static const uint32_t SCAN_TIMEOUT_MS = 250;

    ModbusSettings cfg;
    Job pending = JOB_NONE;
    int pendingA = 0;
    int pendingB = 0;
    int pendingC = 0;
    bool busy = false;
    bool lastOk = false;
    float lastPhValue = NAN;
    float lastDoValue = NAN;

    void loadConfig();
    void saveConfig();
    void openBus(uint32_t baud);
    void setDE(bool transmit);

    // 0 = thành công; còn lại là mã lỗi, xem errorText().
    int readRegisters(uint8_t addr, uint8_t fc, uint16_t start, uint16_t count, uint16_t *out, uint32_t timeoutMs);
    // Ghi 1 thanh ghi (function 0x06). Echo 8 byte nếu thành công.
    int writeRegister(uint8_t addr, uint16_t reg, uint16_t value, uint32_t timeoutMs);
    static const char *errorText(int code);
    static float regsToFloat(uint16_t hi, uint16_t lo);

    void runRead(int samples, int intervalMs);
    void runDo(int samples, int intervalMs);
    void runRegs(int start, int count, int fc);
    // addrOverride > 0 thì ghi tới địa chỉ đó; không thì dùng cfg.addr.
    void runWriteReg(int reg, int value, int addrOverride);
    void runScan();

    void publishEvent(const char *stage, const String &message, JsonDocument *extra = nullptr);
    void waitMs(uint32_t ms);
};

extern PhManager phManager;

#endif // PH_MANAGER_H
