#!/usr/bin/env python3
"""Explicit reset of this disposable TEST ONLY stack and its generated secrets."""
import shutil
import subprocess

from labstate import lab_state

state = lab_state(reset=True)
root = state.parent
subprocess.run(['docker', 'compose', '-f', str(root / 'compose.yml'), '--profile', 'clients',
                'down', '-v', '--rmi', 'all'], check=True)
if state.exists():
    shutil.rmtree(state)
print('TEST ONLY: disposable NetBird stack, owned images/volumes and generated secrets removed.')
