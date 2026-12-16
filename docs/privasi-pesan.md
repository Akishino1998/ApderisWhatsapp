# Privasi dan status baca

Gateway menyimpan penanda untuk pesan sekali lihat, sementara, dan spoiler.
Isinya tidak disimpan atau dimasukkan ke pencarian. Jenis media biasa juga
ditampilkan sebagai penanda hingga pengunduhan tersedia. Pesan yang dicabut
menjadi penanda permanen untuk mencegah pemulihan isi melalui pengiriman ulang.
Perubahan teks menghapus teks lama dari baris pesan dan hasil pencarian.

Status baca internal dicatat per pengguna melalui permintaan eksplisit atas
pesan yang terlihat. Browser mengirim permintaan ketika halaman aktif dan pesan
masuk terlihat di layar. Gateway mengantrekan tanda dibaca WhatsApp untuk
pesan masuk yang memenuhi syarat dan memeriksa izin kembali sebelum mengirim.
Pesan sementara dan sekali lihat tidak menghasilkan tanda dibaca WhatsApp.
Status baca dari perangkat lain dapat berubah melalui WhatsApp.
