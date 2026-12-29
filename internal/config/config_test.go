package config

import (
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	access := map[string]string{"SHOPCOM_ACCESS_TEAM_DOMAIN": "example.cloudflareaccess.com", "SHOPCOM_ACCESS_AUD": "abc"}
	with := func(base map[string]string, more ...string) map[string]string {
		out := map[string]string{}
		for k, v := range base {
			out[k] = v
		}
		for i := 0; i < len(more); i += 2 {
			out[more[i]] = more[i+1]
		}
		return out
	}
	for name, c := range map[string]struct {
		env  map[string]string
		want string // part of the error, or "" for none
	}{
		"behind Access":          {access, ""},
		"as an address":          {with(access, "SHOPCOM_ACCESS_TEAM_DOMAIN", "https://Example.cloudflareaccess.com/"), ""},
		"switched off":           {map[string]string{"SHOPCOM_ACCESS_DISABLED": "true"}, ""},
		"with a proxy":           {map[string]string{"SHOPCOM_ACCESS_DISABLED": "true", "SHOPCOM_CLIENT_IP_HEADER": "Cf-Connecting-Ip"}, ""},
		"a proxy and Access":     {with(access, "SHOPCOM_CLIENT_IP_HEADER", "X-Real-IP"), "SHOPCOM_CLIENT_IP_HEADER"},
		"a header with a colon":  {map[string]string{"SHOPCOM_ACCESS_DISABLED": "true", "SHOPCOM_CLIENT_IP_HEADER": "X-Real-IP: 1"}, "SHOPCOM_CLIENT_IP_HEADER"},
		"nothing":                {nil, "SHOPCOM_ACCESS_DISABLED=true"},
		"half":                   {map[string]string{"SHOPCOM_ACCESS_AUD": "abc"}, "SHOPCOM_ACCESS_TEAM_DOMAIN"},
		"both":                   {with(access, "SHOPCOM_ACCESS_DISABLED", "true"), "contradicts"},
		"not quite true":         {with(access, "SHOPCOM_ACCESS_DISABLED", "yes"), "true or false"},
		"a team elsewhere":       {with(access, "SHOPCOM_ACCESS_TEAM_DOMAIN", "example.com"), "cloudflareaccess.com"},
		"plain http in public":   {with(access, "SHOPCOM_PLAIN_HTTP", "true"), "SHOPCOM_PLAIN_HTTP"},
		"a port that is a word":  {with(access, "SHOPCOM_PORT", "http"), "SHOPCOM_PORT"},
		"a host that is a name":  {with(access, "SHOPCOM_HOST", "localhost"), "SHOPCOM_HOST"},
		"a made-up time zone":    {with(access, "TZ", "Mars/Olympus"), "TZ"},
		"with Google":            {with(access, "SHOPCOM_GOOGLE_CLIENT_ID", "1-a.apps.googleusercontent.com", "SHOPCOM_GOOGLE_CLIENT_SECRET", "hunter2", "SHOPCOM_GOOGLE_EMAIL", "me@example.com"), ""},
		"Google for everyone":    {with(access, "SHOPCOM_GOOGLE_CLIENT_ID", "1-a.apps.googleusercontent.com", "SHOPCOM_GOOGLE_CLIENT_SECRET", "hunter2"), "SHOPCOM_GOOGLE_EMAIL"},
		"Google never filled in": {with(access, "SHOPCOM_GOOGLE_CLIENT_ID", "1-a.apps.googleusercontent.com", "SHOPCOM_GOOGLE_CLIENT_SECRET", "hunter2", "SHOPCOM_GOOGLE_EMAIL", "[[SHOPCOM_GOOGLE_EMAIL]]"), "SHOPCOM_GOOGLE_EMAIL was never filled in"},
		"the secret as the ID":   {with(access, "SHOPCOM_GOOGLE_CLIENT_ID", "hunter2", "SHOPCOM_GOOGLE_CLIENT_SECRET", "x", "SHOPCOM_GOOGLE_EMAIL", "me@example.com"), "SHOPCOM_GOOGLE_CLIENT_ID"},
		"two accounts":           {with(access, "SHOPCOM_GOOGLE_CLIENT_ID", "1-a.apps.googleusercontent.com", "SHOPCOM_GOOGLE_CLIENT_SECRET", "x", "SHOPCOM_GOOGLE_EMAIL", "a@example.com,b@example.com"), "SHOPCOM_GOOGLE_EMAIL"},
		"a profile over http":    {with(access, "SHOPCOM_UCP_PROFILE_URL", "http://example.com"), "SHOPCOM_UCP_PROFILE_URL"},
		"a profile at GitHub":    {with(access, "SHOPCOM_UCP_PROFILE_URL", "https://raw.githubusercontent.com/a/b/main/p.json"), "SHOPCOM_UCP_PROFILE_URL"},
	} {
		t.Run(name, func(t *testing.T) {
			c.env = with(c.env, "SHOPCOM_INITIAL_PASSWORD", "hunter2hunter2")
			got, err := Load(func(k string) string { return c.env[k] })
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				if got.Data != "/data" || got.Address != ":8080" || got.Location.String() != "Europe/Copenhagen" {
					t.Errorf("defaults: %+v", got)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "hunter2") {
				t.Error("the error shows the password")
			}
		})
	}
}
