# Implementasikan UI Chat WhatsApp di APDERISv2 dengan data simulasi

Kerjakan langsung di repositori APDERISv2 yang sedang dibuka. Hasil akhir harus berupa modul kotak masuk bersama yang dapat saya buka dan coba sebagai staf toko. Lanjutkan sampai implementasi, pengujian, dan petunjuk menjalankan selesai. Gunakan bahasa Indonesia untuk UI dan laporan.

## Pelajari proyek dan keputusan OWAFS

1. Baca AGENTS.md yang berlaku. Periksa struktur APDERISv2, komponen, layout, navigasi, routing, autentikasi, izin, konteks toko aktif, tema, dan cara pengujian. Pelajari halaman pelanggan dan servisan serta app/Services/WhatsAppService.php dan app/Models/TokoPelanggan.php jika tersedia. Ikuti stack dan konvensi yang ditemukan. Pertahankan perubahan pengguna dan alur WhatsApp lama.
2. Gunakan H:\Project\OWAFS\APDERISv2Whatsapp sebagai referensi baca-saja. Baca README.md, CONTEXT.md, docs/README.md, rancangan.md, blueprint.md, kebijakan.md, integrasi.md, kontrak.md, pengujian.md, operasional.md di dalam docs, seluruh docs/adr/*.md, docs/api/openapi.json dan docs/api/owafs.postman_collection.json. Jangan menjalankan koleksi Postman. Bedakan keputusan yang sudah disepakati, usulan, dan target Advanced. Jika dokumen tidak dapat diakses, gunakan spesifikasi di bawah dan laporkan bagian yang belum bisa diverifikasi.
3. Sampaikan rencana ringkas, lalu langsung kerjakan. Batasi perubahan pada APDERISv2. Jangan membangun dashboard admin gateway atau aplikasi frontend terpisah.

## Batas simulasi

Tempatkan modul WhatsApp di dalam dashboard toko APDERISv2. Tambahkan menu WhatsApp → Kotak Masuk pada navigasi dashboard toko yang sudah ada. Saat menu dibuka, tampilkan chat di area konten utama dengan tetap memakai layout, navigasi, header, dan konteks toko aktif dari dashboard. Ikuti pola rute dashboard toko. Jangan membuat dashboard baru, membuka aplikasi terpisah, atau menambahkan pemilih toko kedua. Pemilih akun WhatsApp hanya menampilkan nomor milik toko aktif.

- Tampilkan menu WhatsApp → Kotak Masuk mengikuti navigasi proyek. Gunakan sesi, konteks toko dan pemeriksaan akses APDERIS yang sudah ada. Batasi demo ke lingkungan lokal/pengujian melalui konfigurasi proyek. Lindungi rute langsung dan menu. Jangan membuka akses produksi atau mengubah peran pengguna asli.
- Tampilkan penanda tetap “Simulasi · Pesan tidak dikirim ke WhatsApp”. Semua akun, percakapan, pelanggan, servisan, invoice, staf contoh, media dan event menggunakan data sintetis. Jangan mengambil data bisnis asli, menjalankan migrasi, menulis ke database bisnis, memanggil gateway, membuka wa.me, mengirim notifikasi, memasangkan perangkat, atau membuat kredensial.
- Simpan perubahan demo di memori selama halaman terbuka. Pertahankan saat pindah percakapan. Sediakan “Atur ulang demo” dan hentikan timer saat reset, keluar atau berpindah konteks. Tidak perlu dependensi baru jika komponen proyek sudah memadai.

## Pengalaman pengguna

Gunakan pola percakapan yang familier seperti WhatsApp Web dengan identitas visual APDERIS. Utamakan ruang baca dan membalas. Hindari kartu statistik besar di atas chat. Gunakan ikon, font, warna, jarak, mode gelap bila tersedia, dan pola dialog dari proyek.

1. Di desktop tampilkan daftar percakapan di kiri, chat aktif yang fleksibel di tengah, dan detail pelanggan yang bisa ditutup di kanan. Gunakan tinggi layar yang tersisa di bawah navigasi. Daftar dan riwayat bergulir sendiri. Header dan kolom pesan tetap terlihat. Di tablet buka detail sebagai panel geser. Di ponsel gunakan urutan daftar → chat → detail dengan tombol kembali, posisi gulir dan draf yang terjaga.
2. Tampilkan toko aktif, pemilih akun yang diizinkan, status koneksi, pencarian dan filter Semua, Belum dibaca, Belum dibalas, Ditugaskan ke saya, Menunggu pelanggan, Selesai, serta Grup bila diizinkan. Setiap baris menampilkan nama atau nomor, cuplikan, waktu, jumlah belum dibaca dan penanggung jawab bila ada. Cari nama, nomor dan teks pesan. Memilih hasil pesan membuka posisi yang cocok.
3. Di ruang chat tampilkan identitas kontak, pemisah tanggal, penanda pesan baru, waktu lokal, pengirim, indikator rekan sedang mengetik, pesan masuk dan keluar, serta asal pesan. Bedakan staf APDERIS, sistem otomatis, perangkat tertaut dan pelanggan. Jangan menebak nama staf untuk pesan dari HP. Saat membaca riwayat lama, pertahankan posisi gulir dan tampilkan tombol pesan baru. Muat riwayat sebelumnya dengan cursor simulasi.
4. Buat kolom pesan multibaris, tombol kirim, Enter untuk kirim dan Shift+Enter untuk baris baru. Hormati input IME. Cegah pesan kosong dan klik ganda. Sediakan templat balasan cepat yang mengisi draf agar bisa diperiksa sebelum dikirim. Pisahkan draf per pengguna, toko, akun dan percakapan.
5. Tampilkan contoh gambar dan dokumen lokal saat dibuka, media tidak tersedia, pesan diedit, dihapus, kedaluwarsa dan sekali lihat. Gunakan penanda tanpa isi lama untuk konten yang sudah tidak boleh tampil, termasuk di pencarian dan cuplikan. Jangan membuat endpoint unggah fiktif. Sembunyikan aksi yang belum didukung.
6. Sediakan kondisi memuat, daftar kosong, belum memilih chat, pencarian kosong, gagal memuat dengan coba lagi, akses dicabut, akun terputus dan arsip hanya-baca. Gunakan label aksesibel, fokus keyboard yang terlihat, status dengan teks dan ikon, dan pastikan teks panjang tidak merusak layout.

## Layanan pelanggan APDERIS

- Panel kanan menampilkan profil, label, riwayat servisan, status perbaikan, dan invoice simulasi. Gunakan contoh percakapan tentang biaya, progres perbaikan dan pengambilan perangkat. Contoh balasan cepat “Halo Kak, perangkatnya sudah selesai diperbaiki dan bisa diambil hari ini.”
- Cocokkan pelanggan aktif dalam toko yang sama memakai no_wa, lalu no_hp jika no_wa kosong. Normalisasi nomor Indonesia pada kedua sisi. Tautkan otomatis hanya bila ada satu kecocokan pasti dengan nomor terverifikasi. Untuk nol atau beberapa kandidat, sediakan pencarian dan tautan manual, termasuk opsi lepas tautan. Pertahankan pilihan manual. Jangan mengaitkan grup dengan satu pelanggan dari nomor anggota.
- Buat penugasan staf, tambah/hapus label, catatan internal bertanda “Hanya untuk tim”, dan perubahan status penanganan berfungsi secara lokal. Pisahkan catatan dari input balasan dan riwayat WhatsApp. Penugasan tidak mengunci hak balas staf lain. Pesan pelanggan baru setelah selesai membuka siklus baru.
- Pisahkan status baca internal per pengguna, tanda diterima/dibaca WhatsApp per penerima, dan status penanganan tim. Membaca chat tidak otomatis menyelesaikan kasus atau menandainya sudah dibalas.
- Hitung respons dari pesan pelanggan pertama yang belum ditangani sampai balasan manusia pertama berstatus sent. Abaikan pesan otomatis, catatan, indikator mengetik dan sinkronisasi lama. Contoh uji WITA dengan pesan masuk 09.00, balasan otomatis 09.01, pesan kedua 09.02 dan balasan staf terkirim 09.04 harus menghasilkan 4 menit.

## Struktur data dan simulasi event

- Pisahkan komponen UI, logika keadaan, penyedia data gateway simulasi, dan data layanan pelanggan APDERIS. Ikuti pola proyek. Komponen tidak membaca fixture langsung. Buat antarmuka yang nantinya dapat diisi adapter HTTP dan WebSocket tanpa menulis ulang UI. Implementasikan hanya adapter simulasi sekarang.
- Cocokkan bentuk permintaan, respons, cursor, dan event dengan draf OpenAPI serta kontrak. ID gateway berupa UUID, external_id toko tetap teks termasuk nol di depan, waktu UTC RFC 3339 ditampilkan menurut zona waktu aplikasi. Gunakan source apderis, system, device atau customer. Simpan metadata lokal seperti label dan penugasan terpisah dari payload gateway. Dokumentasikan asumsi untuk bidang yang belum ditentukan.
- Simulasikan penerimaan pesan teks dengan conversation_id, type text, text dan kunci idempotensi per tindakan. Respons 202 berarti queued. Tampilkan transisi queued → sending → sent, diikuti tanda diterima dan dibaca terpisah. Dukung contoh scheduled, cancelled, expired, failed dan unknown. Batalkan hanya pekerjaan yang belum mulai dikirim. Terapkan masa antrean manual 15 menit dari jadwal kirim. Untuk unknown tampilkan “Status pengiriman belum pasti” dan cegah kirim ulang otomatis atau pengalihan ke jalur manual.
- Sediakan panel kecil “Skenario demo” yang dapat ditutup untuk memicu pesan masuk, rekan mengetik, kegagalan, konfirmasi terlambat, koneksi putus/pulih, event duplikat dan pencabutan izin. Gunakan event_id dan revision untuk mencegah duplikasi atau status mundur. Saat tersambung kembali simulasikan pengambilan perubahan dari cursor. Abaikan respons tertunda milik konteks sebelumnya.
- Siapkan minimal dua toko simulasi terisolasi, satu akun aktif per toko dan contoh arsip nomor lama, sekitar 12 percakapan bervariasi, satu riwayat cukup panjang untuk pagination, grup dan pelanggan bernomor ambigu. Gunakan waktu relatif terhadap hari demo. Skenario lintas toko dan peran harus tetap dibatasi oleh akses pengguna. Gunakan pengujian terisolasi untuk skenario di luar izin sesi.

## Hak akses

Periksa akses toko aktif dan izin pada rute, sumber data simulasi dan tindakan UI. Petakan ke mekanisme izin proyek. Bila izin baru belum tersedia, batasi akses demo secara lokal menggunakan pemeriksaan yang sudah ada dan dokumentasikan pemetaannya. Simulasi izin hanya boleh mengurangi akses sesi.

- whatsapp.view untuk daftar, riwayat, pencarian, media dan event.
- Tambahkan whatsapp.group untuk grup, termasuk judul, cuplikan dan hitungan.
- Tambahkan whatsapp.send untuk mengirim atau menjadwalkan pada akun aktif.
- Tambahkan whatsapp.archive untuk membaca akun arsip. Larang pengiriman dari arsip.
- Hanya pemilik atau whatsapp.manage untuk simulasi hubungkan/putuskan akun. Gunakan ilustrasi QR yang tidak dapat dipindai dan status kedaluwarsa.
- Terapkan batas yang sama pada catatan dan penugasan. Bersihkan data yang tak lagi diizinkan saat akses berubah. Jangan mencatat isi pesan atau rahasia ke log.

## Verifikasi dan hasil akhir

Jalankan build, lint dan pengujian relevan sesuai proyek. Tambahkan tes untuk isolasi toko dan grup, arsip, kecocokan pelanggan, catatan internal, pengiriman ganda, event terlambat, status unknown dan perhitungan respons. Uji alur buka chat → balas → terima pesan → tugaskan → catat → selesaikan → terima pesan baru. Periksa desktop, tablet dan ponsel, termasuk lebar 390 px, dengan browser bila tersedia. Pastikan tidak ada panggilan WhatsApp nyata. Perbaiki masalah yang ditemukan.

Berikan rute halaman, cara mengaktifkan dan mereset simulasi, langkah mencoba skenario, ringkasan file yang berubah, hasil tes, bagian yang belum terverifikasi dan titik integrasi gateway kelak. Sertakan tangkapan layar jika tersedia. Jangan mengklaim fitur sudah terhubung ke WhatsApp.
