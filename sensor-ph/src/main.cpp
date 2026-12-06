#include <Arduino.h>
#include <ArduinoJson.h>
#include <WiFi.h>

#include "config/ConfigManager.h"
#include "log/RemoteLog.h"
#include "mqtt/MQTTHandler.h"
#include "ph/PhManager.h"
#include "portal/WebPortal.h"
#include "tds/TdsManager.h"

const int BUTTON_PIN = 9;  // nút BOOT trên ESP32-C3 Super Mini
const int LED_PIN = 8;     // LED xanh, mức LOW là sáng
const unsigned long BUTTON_HOLD_TIME = 3000;
const unsigned long WIFI_RETRY_MS = 30000;
const unsigned long MQTT_RETRY_MIN_MS = 5000;
const unsigned long MQTT_RETRY_MAX_MS = 60000;

unsigned long buttonPressStartTime = 0;
bool buttonIsPressed = false;
unsigned long lastHeartbeat = 0;

static void publishCommandError(const String &message) {
    LOGLN("[Command] " + message);
    if (!mqttHandler.isConnected()) return;
    JsonDocument doc;
    doc["device_id"] = currentConfig.device_id;
    doc["stage"] = "command_error";
    doc["message"] = message;
    String payload;
    serializeJson(doc, payload);
    mqttHandler.publish("event", payload);
}

static bool parseState(JsonVariantConst v, bool &on) {
    if (v.is<bool>()) {
        on = v.as<bool>();
        return true;
    }
    if (v.is<int>()) {
        on = v.as<int>() != 0;
        return true;
    }
    if (v.is<const char *>()) {
        String s = v.as<const char *>();
        s.toLowerCase();
        s.trim();
        if (s == "on" || s == "true" || s == "1") {
            on = true;
            return true;
        }
        if (s == "off" || s == "false" || s == "0") {
            on = false;
            return true;
        }
    }
    return false;
}

// {"action":"ph","samples":10,"interval_ms":500}
// {"action":"do","samples":10,"interval_ms":500}  // DO RS485 addr do_addr (mặc định 2)
// {"action":"power","sensor":"tds"|"all","state":true|false,"max_on_s":300} | {"action":"power_status"}
// {"action":"tds","samples":20,"interval_ms":100}
// {"action":"modbus_config","addr":1,"do_addr":2,"baud":4800,...}
// {"action":"get_config"} | {"action":"read_regs","start":0,"count":10,"fc":3}
// {"action":"write_reg","reg":2000,"value":2}  // 0x07D0 = địa chỉ slave (DO/pH Renke)
// {"action":"scan"}
void handleMqttCommand(const String &msg) {
    JsonDocument doc;
    if (deserializeJson(doc, msg)) {
        publishCommandError("JSON không hợp lệ. Ví dụ: {\"action\":\"ph\"}");
        return;
    }

    String action = doc["action"] | "";
    action.toLowerCase();
    action.trim();
    if (action.length() == 0) {
        publishCommandError("Thiếu action.");
        return;
    }

    LOGF("[Command] action=%s\n", action.c_str());
    if (action == "ph" || action == "measure" || action == "measure_all" || action == "all") {
        phManager.requestRead(doc["samples"] | 0, doc["interval_ms"] | 0);
        return;
    }
    if (action == "do" || action == "oxy" || action == "oxygen") {
        phManager.requestDo(doc["samples"] | 0, doc["interval_ms"] | 0);
        return;
    }
    if (action == "tds") {
        tdsManager.requestRead(doc["samples"] | 0, doc["interval_ms"] | 0);
        return;
    }
    if (action == "power") {
        String sensor = doc["sensor"] | "";
        sensor.toLowerCase();
        sensor.trim();
        bool on = false;
        if (sensor.length() == 0 || !parseState(doc["state"], on)) {
            publishCommandError("Lệnh power cần sensor và state. Ví dụ: {\"action\":\"power\",\"sensor\":\"tds\",\"state\":true}");
            return;
        }
        int maxOnS = doc["max_on_s"] | 0;
        tdsManager.setPower(sensor, on, maxOnS > 0 ? (uint32_t)maxOnS : 0);
        return;
    }
    if (action == "power_status") {
        tdsManager.publishPowerStatus();
        return;
    }
    if (action == "modbus_config") {
        phManager.applyConfig(doc);
        return;
    }
    if (action == "get_config") {
        phManager.publishConfig();
        return;
    }
    if (action == "read_regs") {
        phManager.requestRegs(doc["start"] | 0, doc["count"] | 10, doc["fc"] | 0);
        return;
    }
    if (action == "write_reg") {
        if (doc["reg"].isNull() || doc["value"].isNull()) {
            publishCommandError("Lệnh write_reg cần reg và value. Ví dụ đổi địa chỉ DO: {\"action\":\"write_reg\",\"reg\":2000,\"value\":2}");
            return;
        }
        phManager.requestWriteReg(doc["reg"].as<int>(), doc["value"].as<int>());
        return;
    }
    if (action == "do_calibrate" || action == "do_cal") {
        String point = doc["point"] | "";
        point.toLowerCase();
        point.trim();
        int value = 0;
        if (point == "sat100" || point == "100" || point == "full") {
            value = 2;
        } else if (point == "zero" || point == "0") {
            value = 1;
        } else if (!doc["value"].isNull()) {
            value = doc["value"].as<int>();
        }
        if (value != 1 && value != 2) {
            publishCommandError("Lệnh do_calibrate cần point \"sat100\" hoặc \"zero\". Ví dụ: {\"action\":\"do_calibrate\",\"point\":\"sat100\"}");
            return;
        }
        phManager.requestDoCalibrate(value);
        return;
    }
    if (action == "scan") {
        phManager.requestScan();
        return;
    }
    publishCommandError("Action không hỗ trợ: " + action);
}

void setup() {
    Serial.begin(115200);
    pinMode(LED_PIN, OUTPUT);
    digitalWrite(LED_PIN, HIGH);
    delay(1000);

    LOGLN("\n==========================================");
    LOGLN("       ESP32-C3 pH RS485 NODE             ");
    LOGLN("==========================================");

    pinMode(BUTTON_PIN, INPUT_PULLUP);
    phManager.begin();
    tdsManager.begin();

    bool hasConfig = configManager.loadConfig(currentConfig);
    if (!hasConfig || digitalRead(BUTTON_PIN) == LOW) {
        if (!hasConfig) {
            LOGLN("[Main] Chưa có cấu hình WiFi/MQTT. Bắt đầu phát AP...");
        } else {
            LOGLN("[Main] Giữ nút BOOT. Bắt đầu phát AP cấu hình...");
        }
        webPortal.startPortal();
        return;
    }

    LOGF("[Main] Đang kết nối WiFi: %s\n", currentConfig.wifi_ssid.c_str());
    WiFi.mode(WIFI_STA);
    WiFi.setTxPower(WIFI_POWER_8_5dBm);  // anten bo C3 Super Mini kém, công suất cao làm rớt WiFi
    WiFi.persistent(false);
    WiFi.setAutoReconnect(true);
    WiFi.begin(currentConfig.wifi_ssid.c_str(), currentConfig.wifi_pass.c_str());

    unsigned long startAttempt = millis();
    while (WiFi.status() != WL_CONNECTED && millis() - startAttempt < 15000) {
        delay(500);
        Serial.print(".");
    }
    Serial.println();

    mqttHandler.begin(currentConfig);
    mqttHandler.setCallback([](char *topic, byte *payload, unsigned int length) {
        (void)topic;
        String msg;
        for (unsigned int i = 0; i < length; i++) msg += (char)payload[i];
        handleMqttCommand(msg);
    });

    if (WiFi.status() == WL_CONNECTED) {
        LOGLN("[Main] WiFi đã kết nối.");
        LOGF("[Main] IP: %s\n", WiFi.localIP().toString().c_str());
        mqttHandler.reconnect();
    } else {
        LOGLN("[Main] WiFi chưa lên. Giữ STA, thử lại mỗi 30 giây.");
    }
}

void checkButtonHold() {
    if (digitalRead(BUTTON_PIN) == LOW) {
        if (!buttonIsPressed) {
            buttonIsPressed = true;
            buttonPressStartTime = millis();
        } else if (millis() - buttonPressStartTime >= BUTTON_HOLD_TIME) {
            LOGLN("[Button] Giữ BOOT 3 giây. Vào AP cấu hình.");
            buttonIsPressed = false;
            webPortal.startPortal();
        }
    } else if (buttonIsPressed) {
        buttonIsPressed = false;
    }
}

static unsigned long lastWifiTry = 0;
static unsigned long lastMqttTry = 0;
static unsigned long mqttRetryMs = MQTT_RETRY_MIN_MS;

static void checkLinks() {
    unsigned long now = millis();

    if (WiFi.status() != WL_CONNECTED) {
        if (now - lastWifiTry >= WIFI_RETRY_MS) {
            lastWifiTry = now;
            LOGLN("[WiFi] Mất kết nối. Đang nối lại...");
            WiFi.mode(WIFI_STA);
            WiFi.setTxPower(WIFI_POWER_8_5dBm);
            WiFi.begin(currentConfig.wifi_ssid.c_str(), currentConfig.wifi_pass.c_str());
        }
        return;
    }

    if (mqttHandler.isConnected()) {
        mqttRetryMs = MQTT_RETRY_MIN_MS;
        return;
    }

    if (now - lastMqttTry < mqttRetryMs) return;
    lastMqttTry = now;
    if (mqttHandler.reconnect()) {
        mqttRetryMs = MQTT_RETRY_MIN_MS;
    } else {
        mqttRetryMs = min(mqttRetryMs * 2, MQTT_RETRY_MAX_MS);
        LOGF("[MQTT] Thử lại sau %lus\n", mqttRetryMs / 1000);
    }
}

void loop() {
    if (webPortal.isRunning()) {
        webPortal.handlePortal();
        return;
    }

    checkButtonHold();
    checkLinks();
    mqttHandler.handle();
    remoteLog.handle();
    phManager.handle();
    tdsManager.handle();
    digitalWrite(LED_PIN, mqttHandler.isConnected() ? LOW : HIGH);

    if (millis() - lastHeartbeat > 30000) {
        lastHeartbeat = millis();
        if (mqttHandler.isConnected()) {
            JsonDocument doc;
            doc["device_id"] = currentConfig.device_id;
            doc["rssi"] = WiFi.RSSI();
            doc["uptime"] = millis() / 1000;
            doc["state"] = (phManager.isBusy() || tdsManager.isBusy()) ? "MEASURING" : "IDLE";
            doc["power"]["tds"] = tdsManager.isPowered();
            doc["modbus_ok"] = phManager.lastReadOk();
            if (!isnan(phManager.lastPh())) doc["last_ph"] = phManager.lastPh();
            if (!isnan(phManager.lastDo())) doc["last_do"] = phManager.lastDo();
            String telemetry;
            serializeJson(doc, telemetry);
            mqttHandler.publish("telemetry", telemetry);
        }
    }
}
