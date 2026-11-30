"""Isolated Dorker package fixture for the Ponytail comparison."""
from pathlib import Path

__path__.append(str(Path(__file__).resolve().parents[2] / "shared" / "dorker_agent"))
