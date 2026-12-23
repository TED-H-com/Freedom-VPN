"""Storage owned by one disposable NetBird stack. TEST ONLY."""
import json
import os
from pathlib import Path
import re


def lab_state(*, prepare=False, reset=False):
    state = Path(__file__).resolve().parent / '.state'
    if state.is_symlink() or any(p.is_symlink() or (p.is_file() and p.stat().st_nlink != 1)
                                 for p in state.rglob('*')):
        raise SystemExit('TEST ONLY: refusing linked files in the NetBird .state directory')
    prefix = os.environ.get('FVPN_NB_PREFIX', 'fvpn-dev-netbird')
    marker = state / 'prefix'
    fresh = prepare and (not state.exists() or not any(state.iterdir()))
    if not re.fullmatch(r'fvpn-[a-z0-9][a-z0-9-]*', prefix) or (
            not fresh and (not marker.is_file() or marker.read_text().strip() != prefix)):
        raise SystemExit('TEST ONLY: FVPN_NB_PREFIX must own this NetBird .state directory')
    if not reset:
        config = state / 'config.yaml'
        port = os.environ.get('FVPN_NB_API_PORT', '18080')
        if not re.fullmatch('[1-9][0-9]{0,4}', port) or int(port) > 65535:
            raise SystemExit('TEST ONLY: invalid FVPN_NB_API_PORT')
        if not prepare or config.exists():
            if not config.is_file() or json.loads(config.read_text())['server']['exposedAddress'] != (
                    f'http://netbird.example.invalid:{port}'):
                raise SystemExit('TEST ONLY: FVPN_NB_API_PORT must match the prepared NetBird stack')
    return state
