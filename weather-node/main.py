import os
import math
import random
import time
import hashlib
import requests


VALIDATOR_URL = os.getenv("VALIDATOR_URL", "http://localhost:8080")
NODE_COUNT = int(os.getenv("NODE_COUNT", "12"))
SEND_INTERVAL = int(os.getenv("SEND_INTERVAL", "5"))

BASE_LAT = 31.2304
BASE_LNG = 121.4737
GRID_SPACING = 0.002


class WeatherNode:
    def __init__(self, idx: int):
        self.idx = idx
        row = idx // 4
        col = idx % 4
        self.id = f"node-{idx:03d}"
        self.name = f"小区气象站 {idx + 1} 号"
        self.latitude = round(BASE_LAT + row * GRID_SPACING, 6)
        self.longitude = round(BASE_LNG + col * GRID_SPACING, 6)

        self._t_base = 28.0 + random.uniform(-2, 2)
        self._h_base = 65.0 + random.uniform(-5, 5)
        self._w_base = 2.5 + random.uniform(-0.5, 0.5)
        self._malfunction_until = 0.0
        self._malfunction_type = None

    def register(self):
        payload = {
            "id": self.id,
            "name": self.name,
            "latitude": self.latitude,
            "longitude": self.longitude,
        }
        try:
            r = requests.post(f"{VALIDATOR_URL}/register", json=payload, timeout=5)
            if r.status_code == 200:
                print(f"[node] 已注册 {self.name} @ ({self.latitude}, {self.longitude})")
            else:
                print(f"[node] 注册失败 {self.name}: {r.status_code}")
        except Exception as e:
            print(f"[node] 注册异常 {self.name}: {e}")

    def _check_malfunction(self):
        now = time.time()
        if self._malfunction_until > now:
            return

        if random.random() < 0.015:
            self._malfunction_until = now + random.randint(20, 60)
            self._malfunction_type = random.choice(["temperature", "humidity", "wind_speed"])
            print(f"[node] {self.id} 传感器故障: {self._malfunction_type} 持续约{int(self._malfunction_until - now)}秒")

    def read(self):
        self._check_malfunction()
        now = time.time()
        t = self._t_base + math.sin(now / 3600 * math.pi) * 3 + random.gauss(0, 0.4)
        h = self._h_base + math.sin(now / 7200 * math.pi) * 10 + random.gauss(0, 1.5)
        w = max(0.0, self._w_base + random.gauss(0, 0.8))

        if self._malfunction_until > now:
            if self._malfunction_type == "temperature":
                t += random.choice([-15, 15]) + random.uniform(-3, 3)
            elif self._malfunction_type == "humidity":
                h = random.choice([5.0, 95.0]) + random.uniform(-3, 3)
                h = max(0, min(100, h))
            elif self._malfunction_type == "wind_speed":
                w = random.uniform(20, 30)

        return {
            "node_id": self.id,
            "temperature": round(t, 2),
            "humidity": round(h, 2),
            "wind_speed": round(w, 2),
            "recorded_at": now,
        }

    def send(self, reading: dict):
        try:
            r = requests.post(f"{VALIDATOR_URL}/reading", json=reading, timeout=5)
            if r.status_code != 200:
                print(f"[node] 发送失败 {self.id}: {r.status_code}")
        except Exception as e:
            print(f"[node] 发送异常 {self.id}: {e}")


def run():
    nodes = [WeatherNode(i) for i in range(NODE_COUNT)]
    print(f"[node] 启动 {NODE_COUNT} 个模拟节点")

    for node in nodes:
        node.register()
        time.sleep(0.3)

    print(f"[node] 开始每 {SEND_INTERVAL} 秒发送一次数据...")
    while True:
        for node in nodes:
            reading = node.read()
            node.send(reading)
        time.sleep(SEND_INTERVAL)


if __name__ == "__main__":
    run()
