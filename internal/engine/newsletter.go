package engine

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// Newsletter: the widget offers guests the venue's newsletter. A ticked box
// only asks: the guest confirms by email (double opt-in) before they count
// as subscribed.
type Newsletter struct {
	On bool `json:"on,omitempty"`
	// Text: the consent text next to the box; empty languages use the
	// default (NewsletterText).
	Text I18n `json:"text,omitempty"`
}

// MaxNewsletterText: the longest consent text (characters).
const MaxNewsletterText = 500

//go:embed i18n/newsletter.json
var newsletterJSON []byte

// newsletterDefaults: the default consent text by language ({venue} = the
// venue's name).
var newsletterDefaults = func() map[string]string {
	var m map[string]string
	if err := json.Unmarshal(newsletterJSON, &m); err != nil {
		panic(err)
	}
	return m
}()

// NewsletterText is the consent text guests see in lang: the venue's own,
// else the default.
func (v Venue) NewsletterText(lang string) string {
	if v.Newsletter != nil {
		if s := strings.TrimSpace(v.Newsletter.Text[lang]); s != "" {
			return s
		}
	}
	d, ok := newsletterDefaults[lang]
	if !ok {
		d = newsletterDefaults["en"]
	}
	return strings.ReplaceAll(d, "{venue}", v.Name)
}

// NewsletterOn reports whether guests can ask for the newsletter.
func (v Venue) NewsletterOn() bool { return v.Newsletter != nil && v.Newsletter.On }

func (n *Newsletter) validate() error {
	if n == nil {
		return nil
	}
	for _, s := range n.Text {
		if len([]rune(s)) > MaxNewsletterText {
			return cfgErr("newsletter_text", A{"max": MaxNewsletterText})
		}
	}
	return nil
}
