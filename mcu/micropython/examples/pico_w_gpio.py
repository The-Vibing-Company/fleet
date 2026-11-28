"""Example: Raspberry Pi Pico W GPIO & onboard LED controller for Fleet."""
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

led = machine.Pin("LED", machine.Pin.OUT)
relay = machine.Pin(15, machine.Pin.OUT)
state = {"led": False, "relay": False}

mcu = FleetMCU(SERVER_URL, FLEET_TOKEN, "pico-w-01", name="Pico W Bench", hardware="Raspberry Pi Pico W")


@mcu.action("set_led", "Toggle onboard LED", {"on": {"type": "bool", "required": True}})
def set_led(params):
    on = bool(params.get("on", False))
    led.value(1 if on else 0)
    state["led"] = on
    return {"led": on}


@mcu.action("set_relay", "Toggle GPIO15 relay", {"on": {"type": "bool", "required": True}})
def set_relay(params):
    on = bool(params.get("on", False))
    relay.value(1 if on else 0)
    state["relay"] = on
    return {"relay": on}


mcu.run_forever(telemetry_fn=lambda: {
    "led": state["led"],
    "relay": state["relay"],
    "rssi": wlan.status("rssi"),
}, poll_interval_s=1.0)
