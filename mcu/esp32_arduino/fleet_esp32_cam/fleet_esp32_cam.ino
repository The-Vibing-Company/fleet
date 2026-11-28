/*
 * Fleet ESP32-CAM Firmware (Arduino / PlatformIO)
 * Connects to Fleet central server via HTTP ping + JPEG stream push (zero SSH).
 */
#include <WiFi.h>
#include <HTTPClient.h>
#include "esp_camera.h"

const char* WIFI_SSID   = "YOUR_WIFI_SSID";
const char* WIFI_PASS   = "YOUR_WIFI_PASSWORD";
const char* SERVER_URL  = "http://192.168.1.10:8080";
const char* FLEET_TOKEN = "flt_dev_REPLACE_ME";
const char* NODE_ID     = "esp32-cam-01";
const char* NODE_NAME   = "ESP32-CAM";

// AI-Thinker ESP32-CAM pins
#define PWDN_GPIO_NUM  32
#define RESET_GPIO_NUM -1
#define XCLK_GPIO_NUM   0
#define SIOD_GPIO_NUM  26
#define SIOC_GPIO_NUM  27
#define Y9_GPIO_NUM    35
#define Y8_GPIO_NUM    34
#define Y7_GPIO_NUM    39
#define Y6_GPIO_NUM    36
#define Y5_GPIO_NUM    21
#define Y4_GPIO_NUM    19
#define Y3_GPIO_NUM    18
#define Y2_GPIO_NUM     5
#define VSYNC_GPIO_NUM 25
#define HREF_GPIO_NUM  23
#define PCLK_GPIO_NUM  22
#define FLASH_LED_PIN   4

bool streaming = true;
bool flashOn = false;
unsigned long lastPingMs = 0;

void initCamera() {
  camera_config_t config;
  config.ledc_channel = LEDC_CHANNEL_0;
  config.ledc_timer = LEDC_TIMER_0;
  config.pin_d0 = Y2_GPIO_NUM; config.pin_d1 = Y3_GPIO_NUM;
  config.pin_d2 = Y4_GPIO_NUM; config.pin_d3 = Y5_GPIO_NUM;
  config.pin_d4 = Y6_GPIO_NUM; config.pin_d5 = Y7_GPIO_NUM;
  config.pin_d6 = Y8_GPIO_NUM; config.pin_d7 = Y9_GPIO_NUM;
  config.pin_xclk = XCLK_GPIO_NUM; config.pin_pclk = PCLK_GPIO_NUM;
  config.pin_vsync = VSYNC_GPIO_NUM; config.pin_href = HREF_GPIO_NUM;
  config.pin_sccb_sda = SIOD_GPIO_NUM; config.pin_sccb_scl = SIOC_GPIO_NUM;
  config.pin_pwdn = PWDN_GPIO_NUM; config.pin_reset = RESET_GPIO_NUM;
  config.xclk_freq_hz = 20000000;
  config.pixel_format = PIXFORMAT_JPEG;
  config.frame_size = FRAMESIZE_VGA;
  config.jpeg_quality = 12;
  config.fb_count = 2;
  esp_camera_init(&config);
}

void postResult(const String& reqId, bool ok, const String& dataJson) {
  HTTPClient http;
  http.begin(String(SERVER_URL) + "/api/v1/mcu/" + NODE_ID + "/result");
  http.addHeader("Authorization", String("Bearer ") + FLEET_TOKEN);
  http.addHeader("Content-Type", "application/json");
  String body = "{\"req_id\":\"" + reqId + "\",\"ok\":" + (ok ? "true" : "false") + ",\"data\":" + dataJson + "}";
  http.POST(body);
  http.end();
}

void handleCommands(const String& resp) {
  int pos = 0;
  while ((pos = resp.indexOf("\"req_id\":\"", pos)) >= 0) {
    int start = pos + 10;
    int end = resp.indexOf("\"", start);
    if (end < 0) break;
    String reqId = resp.substring(start, end);
    if (resp.indexOf("\"action\":\"set_flash\"", pos) >= 0) {
      flashOn = resp.indexOf("\"on\":true", pos) >= 0;
      digitalWrite(FLASH_LED_PIN, flashOn ? HIGH : LOW);
      postResult(reqId, true, String("{\"flash\":") + (flashOn ? "true" : "false") + "}");
    } else if (resp.indexOf("\"action\":\"start_stream\"", pos) >= 0) {
      streaming = true;
      postResult(reqId, true, "{\"streaming\":true}");
    } else if (resp.indexOf("\"action\":\"stop_stream\"", pos) >= 0) {
      streaming = false;
      postResult(reqId, true, "{\"streaming\":false}");
    }
    pos = end;
  }
}

void pingServer() {
  HTTPClient http;
  http.begin(String(SERVER_URL) + "/api/v1/mcu/" + NODE_ID + "/ping");
  http.addHeader("Authorization", String("Bearer ") + FLEET_TOKEN);
  http.addHeader("Content-Type", "application/json");
  String body = String("{\"name\":\"") + NODE_NAME + "\",\"hardware\":\"ESP32-CAM\","
    "\"capabilities\":{\"actions\":["
      "{\"name\":\"set_flash\",\"description\":\"Toggle flash LED\",\"params\":{\"on\":{\"type\":\"bool\",\"required\":true}}},"
      "{\"name\":\"start_stream\",\"description\":\"Start live camera feed\",\"params\":{}},"
      "{\"name\":\"stop_stream\",\"description\":\"Stop live camera feed\",\"params\":{}}"
    "],\"streams\":[{\"name\":\"camera\",\"format\":\"mjpeg\"}],\"telemetry\":[\"rssi\",\"flash\",\"streaming\"]},"
    "\"telemetry\":{\"rssi\":" + String(WiFi.RSSI()) + ",\"flash\":" + (flashOn ? "true" : "false") + ",\"streaming\":" + (streaming ? "true" : "false") + "}}";
  if (http.POST(body) == 200) {
    handleCommands(http.getString());
  }
  http.end();
}

void pushCameraFrame() {
  camera_fb_t* fb = esp_camera_fb_get();
  if (!fb) return;
  HTTPClient http;
  http.begin(String(SERVER_URL) + "/api/v1/mcu/" + NODE_ID + "/stream/camera");
  http.addHeader("Authorization", String("Bearer ") + FLEET_TOKEN);
  http.addHeader("Content-Type", "image/jpeg");
  http.POST(fb->buf, fb->len);
  http.end();
  esp_camera_fb_return(fb);
}

void setup() {
  pinMode(FLASH_LED_PIN, OUTPUT);
  digitalWrite(FLASH_LED_PIN, LOW);
  initCamera();
  WiFi.begin(WIFI_SSID, WIFI_PASS);
  while (WiFi.status() != WL_CONNECTED) delay(250);
}

void loop() {
  if (millis() - lastPingMs >= 1500) {
    lastPingMs = millis();
    pingServer();
  }
  if (streaming) {
    pushCameraFrame();
  }
  delay(80);
}
