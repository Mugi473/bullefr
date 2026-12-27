#!/bin/bash
# Version PC
set -e; cd "$(dirname "$0")"; bash dist.sh
go build -o bullefr-linux . ; GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o BulleFR.exe .
ls -la bullefr-linux BulleFR.exe
