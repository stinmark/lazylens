"""Allow running the package with ``python -m pulsepipe_digestbot``."""

from .cli import main

if __name__ == "__main__":
    raise SystemExit(main())
