from fastapi.testclient import TestClient

from app.main import app

client = TestClient(app)


def test_health():
    r = client.get("/health")
    assert r.status_code == 200
    assert r.json() == {"status": "ok", "env": "local"}


def test_work_orders_list_and_filter():
    all_orders = client.get("/work-orders").json()
    assert len(all_orders) == 5
    queued = client.get("/work-orders", params={"status": "queued"}).json()
    assert queued and all(w["status"] == "queued" for w in queued)


def test_work_order_by_id_and_404():
    r = client.get("/work-orders/WO-1001")
    assert r.status_code == 200
    assert r.json()["machine_id"] == "press_01"
    assert client.get("/work-orders/nope").status_code == 404


def test_machines():
    machines = client.get("/machines").json()
    assert {m["status"] for m in machines} == {"running", "idle", "down"}
    assert client.get("/machines/press_04").json()["status"] == "down"
    assert client.get("/machines/nope").status_code == 404


def test_production_counts_filters():
    all_counts = client.get("/production-counts").json()
    assert len(all_counts) == 8
    press_02 = client.get("/production-counts", params={"machine_id": "press_02"}).json()
    assert press_02 and all(c["machine_id"] == "press_02" for c in press_02)
    wo = client.get("/production-counts", params={"work_order_id": "WO-1004"}).json()
    assert sum(c["good"] for c in wo) == 155


def test_seed_references_are_consistent():
    machine_ids = {m["id"] for m in client.get("/machines").json()}
    order_ids = {w["id"] for w in client.get("/work-orders").json()}
    for w in client.get("/work-orders").json():
        assert w["machine_id"] in machine_ids
    for c in client.get("/production-counts").json():
        assert c["machine_id"] in machine_ids
        assert c["work_order_id"] in order_ids
