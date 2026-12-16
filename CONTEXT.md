# OWAFS WhatsApp Gateway

Setiap cabang melayani pelanggan melalui nomor WhatsApp sendiri. Tim menggunakan WhatsApp untuk percakapan langsung dan APDERIS dapat mengirim notifikasi otomatis.

## Language

**Aplikasi terhubung**: Aplikasi yang menggunakan layanan gateway dengan akun WhatsApp dan data yang terpisah dari aplikasi lain. APDERIS adalah aplikasi terhubung pertama.

**Toko**: Satu unit usaha di APDERIS, baik pusat maupun cabang. Seorang pemilik dapat memiliki beberapa toko.

**Tenant**: Unit bisnis yang memiliki akun WhatsApp, kuota, dan riwayat percakapan sendiri dalam satu aplikasi terhubung. Di APDERIS, satu toko mewakili satu tenant.

**Izin grup**: Hak untuk melihat seluruh grup pada akun WhatsApp yang dapat diakses pengguna, termasuk grup yang baru diikuti.

**Nomor WhatsApp toko**: Nomor WhatsApp yang digunakan untuk berkomunikasi dengan pelanggan. Satu nomor hanya boleh terhubung ke satu toko pada satu waktu.

**Pemilik toko**: Pihak yang berwenang memberikan akses WhatsApp kepada pengguna dari peran apa pun.

**Akses WhatsApp**: Hak untuk menggunakan WhatsApp yang mensyaratkan akses ke toko terkait sekaligus izin WhatsApp dari pemilik toko. Pemilik toko mengatur izin berdasarkan peran dengan pengecualian per individu.

**Pengelola gateway**: Petugas yang memantau kondisi layanan dan statistik melalui dashboard internal tanpa akses ke isi percakapan melalui dashboard tersebut.

**Pengelola akun WhatsApp**: Pemilik toko atau pengguna yang diberi izin khusus untuk menghubungkan dan memutuskan akun WhatsApp toko.

**Kotak masuk bersama**: Kumpulan percakapan pada satu nomor toko yang dapat ditangani bersama oleh pengguna dengan akses WhatsApp. Pengguna dapat melihat saat rekan sedang mengetik dan tetap dapat membalas.

**Masa simpan percakapan**: Jangka waktu penyimpanan riwayat chat yang ditentukan oleh paket toko.

**Jejak audit**: Catatan internal mengenai tindakan, waktu, dan pelakunya. Untuk pesan keluar, catatan ini membedakan pengguna APDERIS, sistem otomatis, dan sumber lain yang identitas penggunanya tidak diketahui.

**Kuota akun WhatsApp**: Jumlah akun WhatsApp yang boleh dihubungkan sesuai paket toko. Penambahan kuota direncanakan sebagai fitur berbayar.

**Arsip nomor lama**: Riwayat percakapan yang tetap dapat dibaca oleh pengguna berizin setelah nomor diganti. Pengguna tidak dapat mengirim pesan dari arsip.

**Notifikasi otomatis**: Pesan WhatsApp yang dikirim APDERIS kepada penerima saat peristiwa tertentu terjadi.

**Pesan terjadwal**: Chat manual atau notifikasi otomatis yang direncanakan untuk dikirim pada waktu tertentu.

**Kampanye WhatsApp**: Pengiriman promosi kepada segmen pelanggan yang telah menyetujui komunikasi promosi, dengan jadwal dan laporan pengiriman.

**Kuota penyimpanan**: Batas ruang penyimpanan media yang diberikan kepada toko sesuai paketnya.

**Masa tenggang penurunan paket**: Waktu tiga hari bagi pemilik toko untuk memilih nomor yang tetap aktif ketika kuota akun berkurang. Setelah masa ini, akun selebihnya menjadi arsip hanya-baca.

## Layanan pelanggan

**Relasi pelanggan**: Hubungan antara kontak WhatsApp dan data pelanggan di toko yang bersangkutan. Pengguna dapat membuat atau melepas hubungan ini secara manual.

**Status baca internal**: Penanda pesan yang sudah dibaca oleh masing-masing pengguna APDERIS.

**Tanda terima dibaca di WhatsApp**: Konfirmasi melalui WhatsApp kepada pengirim bahwa pesan telah dibaca.

**Status penanganan**: Kondisi percakapan yang berlaku untuk seluruh tim, misalnya menunggu pelanggan atau selesai. Membaca pesan tidak otomatis menyelesaikan percakapan.

**Penanggung jawab percakapan**: Anggota tim yang ditugaskan untuk menindaklanjuti percakapan.

**Catatan internal**: Informasi untuk tim yang menangani percakapan dan tidak dikirim kepada pelanggan.
