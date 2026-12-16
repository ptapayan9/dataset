"""create work_orders and machine_status

Revision ID: 0001
Revises:
Create Date: 2026-12-16
"""
import sqlalchemy as sa
from alembic import op

revision = "0001"
down_revision = None
branch_labels = None
depends_on = None


def upgrade() -> None:
    # machine_status first: work_orders.machine_id references it.
    op.create_table(
        "machine_status",
        sa.Column("id", sa.String(32), primary_key=True),
        sa.Column("name", sa.String(100), nullable=False),
        sa.Column("status", sa.String(16), nullable=False),
        sa.Column("current_work_order", sa.String(32), nullable=True),
        sa.Column("updated_at", sa.DateTime(timezone=True), nullable=False),
        sa.CheckConstraint("status in ('running', 'idle', 'down')", name="ck_machine_status_status"),
    )
    op.create_table(
        "work_orders",
        sa.Column("id", sa.String(32), primary_key=True),
        sa.Column("part_number", sa.String(32), nullable=False),
        sa.Column("description", sa.String(200), nullable=False),
        sa.Column("quantity", sa.Integer, nullable=False),
        sa.Column("status", sa.String(16), nullable=False),
        sa.Column("machine_id", sa.String(32), sa.ForeignKey("machine_status.id"), nullable=False),
        sa.Column("due_date", sa.Date, nullable=False),
        sa.CheckConstraint("status in ('queued', 'in_progress', 'completed')", name="ck_work_orders_status"),
    )
    op.create_index("ix_work_orders_status", "work_orders", ["status"])


def downgrade() -> None:
    op.drop_index("ix_work_orders_status", table_name="work_orders")
    op.drop_table("work_orders")
    op.drop_table("machine_status")
