"""Bare-bones MES demo API: read-only views over JSON seed files."""

import json
import os
from pathlib import Path
from typing import Any

from fastapi import FastAPI, HTTPException

SEED_DIR = Path(os.environ.get("MES_SEED_DIR", Path(__file__).resolve().parent.parent / "seed"))


def load(name: str) -> list[dict[str, Any]]:
    with open(SEED_DIR / f"{name}.json", encoding="utf-8") as f:
        return json.load(f)


WORK_ORDERS = load("work_orders")
MACHINES = load("machines")
PRODUCTION_COUNTS = load("production_counts")

app = FastAPI(title="MES demo", version="0.1.0")


@app.get("/health")
def health() -> dict[str, str]:
    return {"status": "ok", "env": os.environ.get("APP_ENV", "local")}


@app.get("/work-orders")
def list_work_orders(status: str | None = None) -> list[dict[str, Any]]:
    return [w for w in WORK_ORDERS if status is None or w["status"] == status]


@app.get("/work-orders/{work_order_id}")
def get_work_order(work_order_id: str) -> dict[str, Any]:
    for w in WORK_ORDERS:
        if w["id"] == work_order_id:
            return w
    raise HTTPException(status_code=404, detail="work order not found")


@app.get("/machines")
def list_machines() -> list[dict[str, Any]]:
    return MACHINES


@app.get("/machines/{machine_id}")
def get_machine(machine_id: str) -> dict[str, Any]:
    for m in MACHINES:
        if m["id"] == machine_id:
            return m
    raise HTTPException(status_code=404, detail="machine not found")


@app.get("/production-counts")
def list_production_counts(
    machine_id: str | None = None, work_order_id: str | None = None
) -> list[dict[str, Any]]:
    return [
        c
        for c in PRODUCTION_COUNTS
        if (machine_id is None or c["machine_id"] == machine_id)
        and (work_order_id is None or c["work_order_id"] == work_order_id)
    ]
