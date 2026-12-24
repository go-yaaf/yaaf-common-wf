#!/usr/bin/env bash
set -euo pipefail

npx firebase-tools deploy --only hosting --project shieldiot-staging

