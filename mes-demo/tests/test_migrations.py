import json
from pathlib import Path

import pytest
from alembic import command
from alembic.config import Config
from sqlalchemy import create_engine, inspect

ROOT = Path(__file__).resolve().parent.parent
SEED = ROOT / "seed"


@pytest.fixture
def alembic_cfg(tmp_path, monkeypatch):
    monkeypatch.setenv("DATABASE_URL", f"sqlite:///{tmp_path / 'm.db'}")
    cfg = Config(str(ROOT / "alembic.ini"))
    cfg.set_main_option("script_location", str(ROOT / "migrations"))
    return cfg, tmp_path / "m.db"


def test_upgrade_downgrade_upgrade(alembic_cfg):
    cfg, db = alembic_cfg
    engine = create_engine(f"sqlite:///{db}")
    command.upgrade(cfg, "head")
    assert {"work_orders", "machine_status"} <= set(inspect(engine).get_table_names())
    command.downgrade(cfg, "base")
    assert not {"work_orders", "machine_status"} & set(inspect(engine).get_table_names())
    command.upgrade(cfg, "head")
    assert "work_orders" in inspect(engine).get_table_names()


def test_columns_match_seed_data(alembic_cfg):
    cfg, db = alembic_cfg
    command.upgrade(cfg, "head")
    insp = inspect(create_engine(f"sqlite:///{db}"))
    for table, seed in (("work_orders", "work_orders.json"), ("machine_status", "machines.json")):
        cols = {c["name"] for c in insp.get_columns(table)}
        keys = set(json.loads((SEED / seed).read_text())[0])
        assert cols == keys, table
