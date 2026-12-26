from dataclasses import dataclass
from pathlib import Path
import json


@dataclass
class HostSnapshot:
    hostname: str
    kernel: str
    load_avg: tuple[float, float, float]


def export_snapshot(target: Path, snapshot: HostSnapshot) -> None:
    payload = {
        "hostname": snapshot.hostname,
        "kernel": snapshot.kernel,
        "loadAvg": list(snapshot.load_avg),
    }
    target.write_text(json.dumps(payload, indent=2, ensure_ascii=False), encoding="utf-8")


if __name__ == "__main__":
    info = HostSnapshot("node-01", "6.8.0-generic", (0.42, 0.38, 0.31))
    export_snapshot(Path("snapshot.json"), info)
    print("Snapshot exported.")
