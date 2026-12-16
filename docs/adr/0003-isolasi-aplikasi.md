# Pisahkan akun dan data setiap aplikasi

Gateway akan melayani APDERIS dan aplikasi lain yang mungkin memiliki struktur bisnis berbeda. Setiap aplikasi memiliki API key, akun WhatsApp, tujuan webhook, dan data tersendiri tanpa akses lintas aplikasi. Gateway harus membatasi pencarian, media, dan pengiriman event berdasarkan identitas aplikasi, termasuk ketika dua aplikasi menggunakan ID toko yang sama.
