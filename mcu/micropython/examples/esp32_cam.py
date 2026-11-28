"""Example: ESP32-CAM MicroPython live camera stream + flash LED controller for Fleet."""
import camera
import machine
import network
import time
from fleet_mcu import FleetMCU

WIFI_SSID = "YOUR_WIFI_SSID"
WIFI_PASS = "YOUR_WIFI_PASSWORD"
SERVER_URL = "http://192.168.1.10:8080"
FLEET_TOKEN = "flt_dev_REPLACE_ME"

wlan = network.WLAN(network.STA_IF)
wlan.active(True)
wlan.connect(WIFI_SSID, WIFI_PASS)
while not wlan.isconnected():
    time.sleep(0.5)

camera.init(0, format=camera.JPEG)
flash = machine.Pin(4, machine.Pin.OUT)
state = {"streaming": True, "flash": False}

mcu = FleetMCU(SERVER_URL, FLEET_TOKEN, "esp32-cam-01", name="ESP32 Camera", hardware="ESP32-CAM")
mcu.declare_stream("camera", "mjpeg")


@mcu.action("set_flash", "Toggle camera flash LED", {"on": {"type": "bool", "required": True}})
def set_flash(params):
    on = bool(params.get("on", False))
    flash.value(1 if on else 0)
    state["flash"] = on
    return {"flash": on}


@mcu.action("start_stream", "Start pushing camera frames")
def start_stream(_params):
    state["streaming"] = True
    return {"streaming": True}


@mcu.action("stop_stream", "Stop pushing camera frames")
def stop_stream(_params):
    state["streaming"] = False
    return {"streaming": False}


def next_frame():
    if not state["streaming"]:
        return None
    return camera.capture()


mcu.run_forever(
    telemetry_fn=lambda: {"flash": state["flash"], "streaming": state["streaming"]},
    poll_interval_s=0.25,
    stream_fn=next_frame,
)
