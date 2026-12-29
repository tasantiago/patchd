#!/bin/bash
# certs.sh: o que o Windows anota no Registro sobre os certificados, e o que a db da placa traz no Linux
if [ "$OS" = Windows_NT ]; then
  export MSYS_NO_PATHCONV=1; cmd /c ver; reg query 'HKLM\SYSTEM\CurrentControlSet\Control\SecureBoot' /s | sed 's/^/FATO /'; exit 0; fi
ls -la /sys/firmware/efi/efivars/db-* | sed 's/^/FATO /'; mkdir -p cmd/zzdb; cat > cmd/zzdb/main.go <<'G'
package main
import ("fmt";"os";"github.com/tasantiago/patchd/internal/secureboot")
func main(){ b,err:=os.ReadFile("/sys/firmware/efi/efivars/db-d719b2cb-3d3a-4596-a3bc-dad00e67656f"); if err!=nil{fmt.Println("FATO",err);return}; n:=secureboot.Names(b[4:]); fmt.Printf("FATO db %d bytes: %q => %q\n",len(b),n,secureboot.FromDB(n)) }
G
go build -o /tmp/zzdb ./cmd/zzdb && sudo /tmp/zzdb; exit 0
