package main

import (
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"os"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"
)

func main() {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprintln(os.Stderr, "Jalankan dari terminal interaktif.")
		os.Exit(1)
	}
	fmt.Fprint(os.Stderr, "Sandi admin: ")
	password, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil || len(password) < 12 {
		fmt.Fprintln(os.Stderr, "Sandi minimal 12 karakter.")
		os.Exit(1)
	}
	fmt.Fprint(os.Stderr, "Ulangi sandi: ")
	confirm, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil || string(password) != string(confirm) {
		fmt.Fprintln(os.Stderr, "Sandi tidak cocok.")
		os.Exit(1)
	}
	hash, err := bcrypt.GenerateFromPassword(password, 12)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Gagal membuat hash.")
		os.Exit(1)
	}
	secret := make([]byte, 20)
	if _, err = rand.Read(secret); err != nil {
		fmt.Fprintln(os.Stderr, "Gagal membuat kunci MFA.")
		os.Exit(1)
	}
	fmt.Printf("OWAFS_ADMIN_PASSWORD_HASH='%s'\nOWAFS_ADMIN_TOTP_SECRET=%s\n", hash, base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret))
}
