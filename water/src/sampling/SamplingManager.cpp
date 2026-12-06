#include "SamplingManager.h"

#include <ArduinoJson.h>

#include "../config/ConfigManager.h"
#include "../log/RemoteLog.h"
#include "../mqtt/MQTTHandler.h"

SamplingManager samplingManager;

SamplingManager::SamplingManager() {}

void SamplingManager::begin() {
    pinMode(INLET_PUMP_PIN, OUTPUT);
    digitalWrite(INLET_PUMP_PIN, PUMP_OFF_LEVEL);
    pinMode(DRAIN_PUMP_PIN, OUTPUT);
    digitalWrite(DRAIN_PUMP_PIN, PUMP_OFF_LEVEL);
    pinMode(FLOAT_PIN, INPUT_PULLUP);

    floatRaw = readFloatRaw();
    floatFull = floatRaw;
    floatScore = floatFull ? FLOAT_SCORE_MAX : 0;
    floatSampleAt = millis();

    LOGLN("[Sampling] Relay Bơm nạp=GPIO18 | Bơm xả=GPIO19 | Phao=GPIO17");
    LOGF("[Phao] lúc khởi động GPIO17=%d (%s)\n", digitalRead(FLOAT_PIN), floatFull ? "đầy" : "chưa đầy");
}

String SamplingManager::getStateName() const {
    if (activeJob == JOB_INLET) return "FILLING_WATER";
    if (activeJob == JOB_DRAIN) return "DRAINING_WATER";
    return "IDLE";
}

void SamplingManager::emitEvent(const String &stage, const String &message) {
    LOGF("[Sampling Event] [%s] %s\n", stage.c_str(), message.c_str());
    if (!mqttHandler.isConnected()) return;

    JsonDocument doc;
    doc["device_id"] = currentConfig.device_id;
    doc["stage"] = stage;
    doc["state"] = getStateName();
    doc["message"] = message;
    doc["float"] = floatFull;
    doc["level"] = floatFull ? 1 : 0;
    doc["inlet_on"] = isInletOn();
    doc["drain_on"] = isDrainOn();
    if (activeJob != JOB_NONE) {
        doc["duration_s"] = (unsigned long)(jobDurationMs / 1000);
    }
    doc["gpio17"] = (int)digitalRead(FLOAT_PIN);
    doc["float_score"] = floatScore;
    doc["float_raw_changes"] = floatRawChanges;
    String payload;
    serializeJson(doc, payload);
    mqttHandler.publish("event", payload);
}

bool SamplingManager::readFloatRaw() const {
    return digitalRead(FLOAT_PIN) == FLOAT_ACTIVE;
}

void SamplingManager::updateFloat() {
    unsigned long now = millis();
    if (now - floatSampleAt < FLOAT_SAMPLE_MS) return;
    floatSampleAt = now;

    bool raw = readFloatRaw();
    if (raw != floatRaw) {
        floatRaw = raw;
        floatRawChanges++;
    }
    floatScore += raw ? 1 : -1;
    if (floatScore > FLOAT_SCORE_MAX) floatScore = FLOAT_SCORE_MAX;
    if (floatScore < 0) floatScore = 0;

    bool next = floatFull;
    if (!floatFull && floatScore >= FLOAT_SCORE_ON) next = true;
    if (floatFull && floatScore <= FLOAT_SCORE_OFF) next = false;
    if (next == floatFull) return;
    floatFull = next;
    emitEvent("float_changed", floatFull ? "Phao đầy." : "Phao tắt.");
}

// Trả kèm số lần chân phao đổi mức từ lần hỏi trước, để thấy dây phao có nhiễu không.
void SamplingManager::publishWaterLevel() {
    emitEvent("water_level", floatFull ? "Phao đầy." : "Phao chưa đầy.");
    floatRawChanges = 0;
}

bool SamplingManager::isInletOn() const {
    return digitalRead(INLET_PUMP_PIN) == PUMP_ON_LEVEL;
}

bool SamplingManager::isDrainOn() const {
    return digitalRead(DRAIN_PUMP_PIN) == PUMP_ON_LEVEL;
}

void SamplingManager::setInletPump(bool enabled) {
    if (enabled) digitalWrite(DRAIN_PUMP_PIN, PUMP_OFF_LEVEL);
    digitalWrite(INLET_PUMP_PIN, enabled ? PUMP_ON_LEVEL : PUMP_OFF_LEVEL);
    LOGLN(enabled ? "[Pump] BẬT bơm nạp (GPIO18)" : "[Pump] TẮT bơm nạp (GPIO18)");
}

void SamplingManager::setDrainPump(bool enabled) {
    if (enabled) digitalWrite(INLET_PUMP_PIN, PUMP_OFF_LEVEL);
    digitalWrite(DRAIN_PUMP_PIN, enabled ? PUMP_ON_LEVEL : PUMP_OFF_LEVEL);
    LOGLN(enabled ? "[Pump] BẬT bơm xả (GPIO19)" : "[Pump] TẮT bơm xả (GPIO19)");
}

void SamplingManager::stopHardware() {
    setInletPump(false);
    setDrainPump(false);
}

// Tắt bơm trước khi gửi để inlet_on/drain_on trong sự kiện là false.
void SamplingManager::stopJob(const String &stage, const String &message) {
    stopHardware();
    activeJob = JOB_NONE;
    jobStartedMs = 0;
    jobDurationMs = 0;
    emitEvent(stage, message);
}

void SamplingManager::stopAll(const String &stage, const String &message) {
    stopJob(stage, message);
}

static String secondsText(uint32_t durationMs) {
    return String((unsigned long)(durationMs / 1000)) + "s";
}

// Luôn dừng khi phao đầy hoặc hết duration, cái nào tới trước.
void SamplingManager::startInlet(uint32_t durationMs) {
    if (activeJob != JOB_NONE) {
        emitEvent("command_error", "Đang chạy bơm, gửi stop trước khi bơm nạp.");
        return;
    }
    if (floatFull) {
        emitEvent("already_full", "Phao đã đầy. Không bơm.");
        return;
    }
    setInletPump(true);
    activeJob = JOB_INLET;
    jobStartedMs = millis();
    jobDurationMs = durationMs;
    emitEvent("filling", "Bơm nạp: BẬT tới khi phao đầy, tối đa " + secondsText(durationMs) + ".");
}

// Xả theo thời gian, không dựa vào phao.
void SamplingManager::startDrain(uint32_t durationMs) {
    if (activeJob != JOB_NONE) {
        emitEvent("command_error", "Đang chạy bơm, gửi stop trước khi xả.");
        return;
    }
    setDrainPump(true);
    activeJob = JOB_DRAIN;
    jobStartedMs = millis();
    jobDurationMs = durationMs;
    emitEvent("draining", "Bơm xả: BẬT trong " + secondsText(durationMs) + ".");
}

void SamplingManager::inletOff() {
    if (activeJob == JOB_INLET) {
        stopJob("pump_off", "Đã tắt bơm nạp.");
        return;
    }
    if (isInletOn()) setInletPump(false);
    emitEvent("pump_off", "Bơm nạp đã tắt.");
}

void SamplingManager::drainOff() {
    if (activeJob == JOB_DRAIN) {
        stopJob("drain_off", "Đã tắt bơm xả.");
        return;
    }
    if (isDrainOn()) setDrainPump(false);
    emitEvent("drain_off", "Bơm xả đã tắt.");
}

void SamplingManager::handlePump() {
    if (activeJob == JOB_NONE) return;
    bool inlet = activeJob == JOB_INLET;

    if (inlet && floatFull) {
        stopJob("filled", "Phao đầy. Tắt bơm nạp.");
        return;
    }

    if (millis() - jobStartedMs >= jobDurationMs) {
        String seconds = secondsText(jobDurationMs);
        stopJob("time_up", inlet ? "Hết " + seconds + ". Tắt bơm nạp." : "Hết " + seconds + ". Tắt bơm xả.");
    }
}

void SamplingManager::handle() {
    bool connected = mqttHandler.isConnected();
    if (mqttWasConnected && !connected && (activeJob != JOB_NONE || isInletOn() || isDrainOn())) {
        LOGLN("[Sampling] Mất MQTT, tắt cả hai bơm.");
        stopHardware();
        activeJob = JOB_NONE;
        }
    mqttWasConnected = connected;

    updateFloat();
    handlePump();
}
