# Status implementasi

## Tersedia untuk pengujian lokal

- Gateway Go, PostgreSQL, migrasi Flyway sampai V22, isolasi aplikasi dan tenant, kuota akun, pairing QR atau kode, serta pengelolaan sesi.
- REST dan WebSocket dengan JWT berlingkup akun, tiket sekali pakai, pencabutan akses, webhook dengan percobaan ulang, dan antrean pengiriman dengan status ambigu.
- Riwayat, pencarian, tanda baca, balasan dan penerusan teks, edit, hapus, reaksi, jadwal, serta unduhan media masuk dengan pembatasan privasi dan cache terenkripsi.
- Dashboard teknis dengan MFA dan pembatasan IP, peringatan operasional, serta skrip pencadangan dan pemulihan.
- APDERISv2 menyediakan antarmuka inbox, pengelolaan layanan pelanggan, pencocokan pelanggan, persetujuan promosi dan kampanye, serta konfigurasi integrasi backend.

## Pengujian yang telah dilakukan

`./tests/foundation.ps1` lulus dengan PostgreSQL dan Compose terisolasi. Pengujian mencakup migrasi, isolasi, akses browser, antrean, tindakan pesan dan penerusan menggunakan pengirim simulasi. Pengujian fitur PHP terarah dan pemeriksaan sintaks JavaScript juga telah dijalankan. Pengujian ini belum membuktikan pengiriman melalui nomor WhatsApp nyata.

## Pekerjaan dan bukti yang masih diperlukan

- Pengiriman media keluar, lokasi, kontak dan polling, penerusan media, penyebutan anggota, serta pengelolaan anggota dan profil grup.
- Penyambungan pemicu transaksi, invoice dan pengingat ke alur bisnis APDERIS serta pemilihan mode pengiriman per toko.
- Validasi OpenAPI di Swagger UI dan pengujian koleksi Postman terhadap lingkungan staging.
- Pairing dan pengiriman dua arah dengan nomor uji khusus, pengujian browser menyeluruh, pengukuran beban pada VPS sasaran, serta latihan pemulihan cadangan terisolasi.
- Staging dan persetujuan rilis produksi sesuai [target operasional](operasional.md).

Belum ada deployment produksi atau pengiriman WhatsApp nyata dalam pengujian lokal ini.
