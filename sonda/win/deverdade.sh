#!/bin/bash
# deverdade.sh: os testes que instalam de verdade, como no CI, neste Windows.
export PATCHD_TEST_CORRECOES=1; reg query "HKLM\\SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion" //v ProductName | tr -d '\r' | grep Product; go env GOARCH
go run ./cmd/winres -version v0.90.0 -name "Agente patchd" -out cmd/agent
go build -ldflags '-X github.com/tasantiago/patchd/internal/buildinfo.Version=v0.90.0' -o "$RUNNER_TEMP/agente.exe" ./cmd/agent
PATCHD_TEST_AGENTE="$RUNNER_TEMP/agente.exe" go test -v -p 1 -count=1 -run '^(TestInstaladorDoWindows|TestImagemSemRede)DeVerdade$' -timeout 10m ./cmd/agent ./internal/api 2>&1 | cut -c1-700 | tail -90
