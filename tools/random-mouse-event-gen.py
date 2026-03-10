#!/usr/bin/env python3
"""
Simulates a mouse attached to a Roomba: circular movement at uniform speed
in a confined area. Run with sudo to access /dev/uinput.

Usage: sudo python3 tools/roomba_sim.py
Stop:  Ctrl+C
"""

import math
import time
import evdev
from evdev import UInput, ecodes as e

RADIUS   = 15   # pixels — small confined area (30×30 bbox → well below 50×50 threshold)
STEPS    = 60   # steps per full circle
INTERVAL = 0.05 # seconds per step → uniform ~20 steps/sec

ui = UInput({e.EV_REL: [e.REL_X, e.REL_Y]}, name="roomba-sim-mouse")
print(f"[roomba] Virtual mouse created. Circling at radius={RADIUS}px, {STEPS} steps/rev.")
print("[roomba] Watch for [EVDEV] score lines in the daemon output. Ctrl+C to stop.\n")

angle = 0.0
prev_x = RADIUS * math.cos(angle)
prev_y = RADIUS * math.sin(angle)

try:
    while True:
        angle += 2 * math.pi / STEPS
        x = RADIUS * math.cos(angle)
        y = RADIUS * math.sin(angle)
        dx = round(x - prev_x)
        dy = round(y - prev_y)
        prev_x, prev_y = x, y

        if dx or dy:
            ui.write(e.EV_REL, e.REL_X, dx)
            ui.write(e.EV_REL, e.REL_Y, dy)
            ui.syn()

        time.sleep(INTERVAL)
except KeyboardInterrupt:
    print("\n[roomba] Stopped.")
finally:
    ui.close()
