#!/bin/bash
export PATCHD_TEST_CORRECOES=1; go test -v -run 'TestConferenciaDecideQuemSegue|TestImagemQueTrouxeOAgente' ./internal/winmedia 2>&1 | tail -80; go test -v -run 'BIOS|Reinicio' ./cmd/agent 2>&1 | tail -30; exit 0
