// one-off: a confirmed waiting-list entry with a known demo password on
// newtek, for the end-to-end test (removed afterwards)
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"time"

	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/waitlist"
	"golang.org/x/crypto/argon2"
)

func main() {
	ctx := context.Background()
	if os.Getenv("EUROBASE_PROJECT") != "newtek" {
		panic("newtek only")
	}
	eb := store.NewEurobase("newtek", os.Getenv("EUROBASE_API_KEY"), "bk_")
	email := "e2e-demo@example.com"
	id := waitlist.ID(email)
	if len(os.Args) > 1 && os.Args[1] == "delete" {
		fmt.Println(eb.DeleteWaitlist(ctx, id))
		return
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	h := "argon2id$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(argon2.IDKey([]byte(os.Args[1]), salt, 2, 19*1024, 1, 32))
	now := time.Now().UTC()
	e := store.WaitlistEntry{ID: id, Email: email, Lang: "de", Consent: "e2e", CreatedAt: now, ConfirmedAt: &now, DemoHash: &h}
	_ = eb.DeleteWaitlist(ctx, id)
	fmt.Println(eb.InsertWaitlist(ctx, e))
}
