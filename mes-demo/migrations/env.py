import os

from alembic import context
from sqlalchemy import create_engine, pool

config = context.config

# No ORM models: migrations are explicit, so there is no autogenerate target.
target_metadata = None


def database_url() -> str:
    return os.environ.get("DATABASE_URL", "sqlite:///./mes_demo.db")


def run_migrations_offline() -> None:
    context.configure(url=database_url(), literal_binds=True, dialect_opts={"paramstyle": "named"})
    with context.begin_transaction():
        context.run_migrations()


def run_migrations_online() -> None:
    engine = create_engine(database_url(), poolclass=pool.NullPool)
    with engine.connect() as connection:
        context.configure(connection=connection, target_metadata=target_metadata)
        with context.begin_transaction():
            context.run_migrations()


if context.is_offline_mode():
    run_migrations_offline()
else:
    run_migrations_online()
