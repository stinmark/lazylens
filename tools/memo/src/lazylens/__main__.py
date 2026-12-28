"""Allow running the package with ``python -m lazylens``."""

from .cli import main

if __name__ == "__main__":
    raise SystemExit(main())
