#!/bin/bash
# O .pkg feito em Go, aberto e instalado por um Mac de verdade. Só num executor descartável.
D=/private/tmp/pkg; mkdir -p "$D/s"
echo "### o da Apple, para comparar"
printf '#!/bin/sh\nexit 0\n' > "$D/s/postinstall"; chmod +x "$D/s/postinstall"; echo x > "$D/s/x"
pkgbuild --nopayload --scripts "$D/s" --identifier com.exemplo.apple --version 1.0 "$D/a.pkg"; productbuild --package "$D/a.pkg" "$D/p.pkg"
for f in a p; do echo "== $f"; xar -tvf "$D/$f.pkg"; xar --dump-toc=/dev/stdout -f "$D/$f.pkg" | head -60; done
mkdir -p "$D/xa" && (cd "$D/xa" && xar -xf "$D/p.pkg"; cat Distribution; cat a.pkg/PackageInfo; file a.pkg/Scripts; gunzip -c < a.pkg/Scripts | head -c 200 | xxd | head -5)
echo "### o nosso"
go test -c -o "$D/t" ./internal/macpkg && "$D/t" -test.v -test.run DeVerdade; sudo -n env PATCHD_TEST_CORRECOES=1 "$D/t" -test.v -test.run DeVerdade
echo "### recibos"; pkgutil --pkgs | grep exemplo
echo "### o registro do Instalador"; tail -30 /var/log/install.log | cut -c1-220
