package main

// Display names (card #126). In LOBBY only, PUT /teams/me {"displayName": NAME} sets the name the room shows
// for this house (spicerush/.../api/TeamProfileController.java). The engine refuses it outside LOBBY (409, no
// code), refuses a name another team uses or holds as its fixed name (409 DISPLAY_NAME_TAKEN, compared without
// case or spacing), and validates it with config/DisplayNameValidator.java: no control or bidi characters, at
// most 40 characters after trimming, at least one visible character. We check a stricter subset locally
// (printable ASCII only, so NFC normalization changes nothing) and refuse names that would give the seat away.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"hackitall/bot/internal/scoutlog"
)

const maxNameLen = 40 // DisplayNameValidator: at most 40 code points after trimming

// giveaway: words no request of ours may carry (display names included), compared without case.
var giveaway = []string{"scout", "decoy", "probe", "sandbag", "test", "hackitall"}

// leaks reports the first give-away word in s, case-insensitive ("" = none).
func leaks(s string) string {
	low := strings.ToLower(s)
	for _, w := range giveaway {
		if strings.Contains(low, w) {
			return w
		}
	}
	return ""
}

// validName checks a display name locally: printable ASCII letters, digits, space and ._-'+&!#(), trimmed,
// 1..40 characters, at least one letter or digit, no give-away word. It returns the trimmed name.
func validName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("display name is empty")
	}
	if len(name) > maxNameLen {
		return "", fmt.Errorf("display name %q is over %d characters", name, maxNameLen)
	}
	visible := false
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			visible = true
		case strings.ContainsRune(" ._-'+&!#()", r):
		default:
			return "", fmt.Errorf("display name %q: character %q not allowed (ASCII letters, digits, space and ._-'+&!#() only)", name, r)
		}
	}
	if !visible {
		return "", fmt.Errorf("display name %q has no letter or digit", name)
	}
	if strings.Contains(name, "  ") {
		return "", fmt.Errorf("display name %q has a double space", name)
	}
	if w := leaks(name); w != "" {
		return "", fmt.Errorf("display name %q contains %q: pick a name that looks like a main bot", name, w)
	}
	return name, nil
}

// nameCandidates: NAME, then NAME + " " + each fallback suffix (in order), each validated; invalid ones are
// dropped with a reason. A fallback that would push the name over 40 characters cuts NAME, not the suffix.
func nameCandidates(name string, fallbacks []string) (out []string, dropped []string) {
	seen := map[string]bool{}
	add := func(c string) {
		v, err := validName(c)
		if err != nil {
			dropped = append(dropped, err.Error())
			return
		}
		if k := strings.ToUpper(v); !seen[k] {
			seen[k] = true
			out = append(out, v)
		}
	}
	base := strings.TrimSpace(name)
	add(base)
	for _, f := range fallbacks {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		b := base
		if over := len(b) + 1 + len(f) - maxNameLen; over > 0 {
			if over >= len(b) {
				dropped = append(dropped, fmt.Sprintf("fallback %q leaves no room for the name", f))
				continue
			}
			b = strings.TrimSpace(b[:len(b)-over])
		}
		add(b + " " + f)
	}
	return out, dropped
}

func splitList(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// nameOutcome of one PUT /teams/me.
type nameOutcome int

const (
	nameSet     nameOutcome = iota // the server took it
	nameTaken                      // DISPLAY_NAME_TAKEN: try the next candidate
	nameInvalid                    // 400: the server's validator refused it: try the next candidate
	nameStop                       // wrong phase, auth, network or anything else: give up for this game
)

func classifyName(status int, body []byte, err error) nameOutcome {
	if err != nil || status == 0 {
		return nameStop
	}
	if status >= 200 && status < 300 {
		return nameSet
	}
	var e struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(body, &e)
	switch {
	case e.Code == "DISPLAY_NAME_TAKEN":
		return nameTaken
	case status == http.StatusBadRequest:
		return nameInvalid
	}
	return nameStop
}

// setDisplayName tries each candidate in order until one is taken by the server. It never fails the run: the
// outcome is logged (meta "display-name") and returned.
func (s *scout) setDisplayName(ctx context.Context) string {
	cands, dropped := nameCandidates(s.o.display, splitList(s.o.fallbacks))
	for _, d := range dropped {
		s.rec.Write(scoutlog.Record{Kind: "meta", Event: "display-name", Note: "skipped: " + d})
	}
	for _, c := range cands {
		st, data, err := s.api.call(ctx, http.MethodPut, "/teams/me", map[string]string{"displayName": c}, "name")
		switch classifyName(st, data, err) {
		case nameSet:
			s.rec.Write(scoutlog.Record{Kind: "meta", Event: "display-name", Note: "set " + c})
			return c
		case nameTaken:
			s.rec.Write(scoutlog.Record{Kind: "meta", Event: "display-name", Note: "taken " + c})
		case nameInvalid:
			s.rec.Write(scoutlog.Record{Kind: "meta", Event: "display-name", Note: fmt.Sprintf("refused %s (HTTP %d)", c, st)})
		default:
			s.rec.Write(scoutlog.Record{Kind: "meta", Event: "display-name", Note: fmt.Sprintf("gave up at %s (HTTP %d %v)", c, st, err)})
			return ""
		}
	}
	s.rec.Write(scoutlog.Record{Kind: "meta", Event: "display-name", Note: "no candidate left: the room shows the team name"})
	return ""
}
