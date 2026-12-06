#ifndef SAMPLING_MANAGER_H
#define SAMPLING_MANAGER_H

#include <Arduino.h>

enum ActiveJob {
    JOB_NONE = 0,
    JOB_INLET,
    JOB_DRAIN
};

// Một phao, hai bơm. Firmware chỉ làm theo lệnh; backend quyết định khi nào bơm, xả.
// Firmware vẫn tự tắt bơm khi phao đầy (bơm nạp), hết duration, hoặc mất MQTT.
class SamplingManager {
public:
    SamplingManager();
    void begin();
    void handle();

    void startInlet(uint32_t durationMs);
    void startDrain(uint32_t durationMs);
    void inletOff();
    void drainOff();
    void stopAll(const String &stage, const String &message);
    void publishWaterLevel();
    String getStateName() const;
    bool isFull() const { return floatFull; }

private:
    ActiveJob activeJob = JOB_NONE;
    unsigned long jobStartedMs = 0;
    unsigned long jobDurationMs = 0;

    bool floatFull = false;
    bool floatRaw = false;
    int floatScore = 0;
    unsigned long floatSampleAt = 0;
    uint32_t floatRawChanges = 0;
    bool mqttWasConnected = false;

    // Mỗi 20 ms cộng/trừ điểm theo mức chân phao; đủ 35/40 mới đổi trạng thái (khoảng 0,7 s nếu tín hiệu sạch).
    // Dây phao hở hay nhiễu, nên không đòi chân đứng yên liên tục như kiểu chống rung thường.
    const unsigned long FLOAT_SAMPLE_MS = 20;
    const int FLOAT_SCORE_MAX = 40;
    const int FLOAT_SCORE_ON = 35;
    const int FLOAT_SCORE_OFF = 5;

    const uint8_t INLET_PUMP_PIN = 18;
    const uint8_t DRAIN_PUMP_PIN = 19;
    const uint8_t FLOAT_PIN = 17;
    // Module relay 2 kênh có opto, kích mức cao.
    const uint8_t PUMP_ON_LEVEL = HIGH;
    const uint8_t PUMP_OFF_LEVEL = LOW;
    const uint8_t FLOAT_ACTIVE = LOW;

    bool readFloatRaw() const;
    void updateFloat();
    void handlePump();
    void stopJob(const String &stage, const String &message);
    void stopHardware();

    bool isInletOn() const;
    bool isDrainOn() const;
    void setInletPump(bool enabled);
    void setDrainPump(bool enabled);

    void emitEvent(const String &stage, const String &message);
};

extern SamplingManager samplingManager;

#endif // SAMPLING_MANAGER_H
