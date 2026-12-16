# APDERIS menyimpan data layanan pelanggan

Penugasan, catatan internal, label pelanggan, status penanganan dan statistik respons mengikuti izin serta proses kerja masing-masing toko di APDERIS. APDERIS menyimpan data tersebut dengan referensi UUID akun dan percakapan gateway, sehingga gateway tetap bisa melayani aplikasi lain. Konsekuensinya, APDERIS perlu menangani webhook terlambat dan berulang agar status dan statistik konsisten.
