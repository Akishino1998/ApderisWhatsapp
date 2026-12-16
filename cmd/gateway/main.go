package main

import (
	"fmt"
	"os"

	"whatsapp.apderis.com/gateway/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("Konfigurasi valid untuk port %d. Server HTTP belum tersedia.\n", cfg.Port)
}
