"""Cold-start comparison, same harness for python imports and the ernest binary.

Run: bench\\venv\\Scripts\\python.exe bench\\coldstart.py
"""
import subprocess
import sys
import time

EXE = r"C:\Users\ASUS\OneDrive\Desktop\ernest\ernest.exe"


def timed(cmd):
    best = None
    for _ in range(3):
        t0 = time.perf_counter()
        subprocess.run(cmd, capture_output=True, check=True)
        ms = (time.perf_counter() - t0) * 1000
        best = ms if best is None else min(best, ms)
    return best


print("--- python framework imports (best of 3, fresh interpreter each) ---")
for m in ["langchain_core", "langchain", "langgraph", "crewai", "langsmith"]:
    ms = timed([sys.executable, "-c", f"import {m}"])
    print(f"import {m:<14} {ms:8.0f} ms")

print("--- ernest binary (best of 3) ---")
ms = timed([EXE, "version"])
print(f"ernest.exe version     {ms:8.0f} ms")
