# Tindak lanjut audit gateway — 17 Desember 2026

## Perubahan

- Callback webhook, introspeksi, dan otorisasi pengiriman memerlukan daftar host dan port dari operator. DNS diperiksa saat koneksi, termasuk IPv6 dan alamat privat. Redirect dan proxy HTTP dinonaktifkan. Tujuan internal memerlukan daftar persetujuan tersendiri.
- Autentikasi melepaskan koneksi sebelum menjalankan handler. Handler yang mengelola transaksi sendiri berjalan tanpa transaksi autentikasi yang masih ditahan.
- Unduhan media diproses dalam memori terbatas. Cache tetap menggunakan enkripsi.
- Konfigurasi produksi mewajibkan mode PostgreSQL `verify-full` dan kunci media independen.
- WebSocket memeriksa Origin sebelum upgrade dan membatasi koneksi total serta koneksi yang menunggu autentikasi.
- CI menjalankan pemindaian Go dan image. Pembaruan dependensi dijadwalkan mingguan. Image memperbarui paket Alpine saat build.

## Verifikasi lokal

- `go test ./...` dan `go vet ./...` lulus.
- `tests/foundation.ps1` dan `tests/tenants.ps1` lulus dengan Docker dan PostgreSQL terisolasi, termasuk uji konkurensi pool satu koneksi.
- Uji callback mencakup alamat privat, IPv6, jawaban DNS campuran, dan redirect.
- `govulncheck` melaporkan tidak ada kerentanan.
- Trivy pada image hasil build melaporkan 0 temuan HIGH/CRITICAL yang memiliki versi perbaikan. Temuan tanpa versi perbaikan tidak termasuk dalam angka ini.

## Sebelum produksi

Operator perlu mengisi daftar callback, memasang sertifikat CA PostgreSQL dan kunci media, serta menguji TLS dan aturan firewall, egress, batas reverse proxy, enkripsi disk dan cadangan di lingkungan tujuan. Siapkan prosedur rotasi dan pemulihan kunci media untuk data lama. Integrasi APDERIS dan jaringan produksi belum diuji dalam pekerjaan ini.
