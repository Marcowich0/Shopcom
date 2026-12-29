// Package config reads the settings of the server from the environment.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Config is the validated configuration.
type Config struct {
	// Data is the folder for the database.
	Data string
	// Address is where the server listens.
	Address string
	// AccessTeam and AccessAudience are empty if Cloudflare Access is switched off.
	AccessTeam     string
	AccessAudience string
	// ClientIPHeader is the header in which the proxy in front of Shopcom puts the
	// visitor's address, or empty if there is none. With Access it is Cloudflare's.
	ClientIPHeader string
	// InitialPassword is used if the database has no password yet.
	InitialPassword string
	// The OAuth client at Google, and the address of the one account that may sign in. All
	// are empty if the password is used.
	GoogleClientID, GoogleClientSecret, GoogleEmail string
	// PlainHTTP means the browser reaches the server without https.
	PlainHTTP bool
	// UCPProfileURL is the public address of the agent profile that AV-Cables' API
	// asks for. Without it, that shop is not searched.
	UCPProfileURL string
	Location      *time.Location
}

const (
	defaultData = "/data"
	defaultPort = "8080"
	defaultZone = "Europe/Copenhagen"
)

var teamDomain = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*\.cloudflareaccess\.com$`)

var emailAddress = regexp.MustCompile(`^[^@\s,;]+@[^@\s,;]+\.[^@\s,;]+$`)

var headerName = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

var atGitHub = regexp.MustCompile(`(?i)(^|\.)(github\.com|github\.io|githubusercontent\.com)$`)

// placeholder is what a deployment leaves behind when it has no value for a variable.
// Unnoticed, it would become the password.
var placeholder = regexp.MustCompile(`\[\[[^\[\]]*\]\]|^\$\{[^{}]*\}$|^\{\{[^{}]*\}\}$`)

// Local returns the address at which the server can be reached from the same machine,
// for the health check.
func Local(getenv func(string) string) (string, error) {
	port, err := readPort(getenv)
	host := getenv("SHOPCOM_HOST")
	if ip := net.ParseIP(host); ip == nil || ip.IsUnspecified() {
		if host = "127.0.0.1"; ip != nil && ip.To4() == nil {
			host = "::1"
		}
	}
	return net.JoinHostPort(host, port), err
}

func readPort(getenv func(string) string) (string, error) {
	port := or(getenv("SHOPCOM_PORT"), defaultPort)
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("SHOPCOM_PORT must be a port number, not %q", port)
	}
	return port, nil
}

// Load reads the configuration. The error names everything that is wrong, and never
// contains a password or another secret.
func Load(getenv func(string) string) (Config, error) {
	var errs []error
	wrong := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	get := func(name string) string {
		v := getenv(name)
		if placeholder.MatchString(v) {
			wrong("%s was never filled in: it still is a placeholder", name)
			return ""
		}
		return v
	}
	flag := func(name string) bool {
		switch v := get(name); v {
		case "", "false":
		case "true":
			return true
		default:
			wrong("%s must be true or false, not %q", name, v)
		}
		return false
	}

	c := Config{
		Data:               or(get("SHOPCOM_DATA"), defaultData),
		InitialPassword:    get("SHOPCOM_INITIAL_PASSWORD"),
		GoogleClientID:     strings.TrimSpace(get("SHOPCOM_GOOGLE_CLIENT_ID")),
		GoogleClientSecret: strings.TrimSpace(get("SHOPCOM_GOOGLE_CLIENT_SECRET")),
		GoogleEmail:        strings.TrimSpace(get("SHOPCOM_GOOGLE_EMAIL")),
		PlainHTTP:          flag("SHOPCOM_PLAIN_HTTP"),
		UCPProfileURL:      get("SHOPCOM_UCP_PROFILE_URL"),
		AccessTeam:         strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(get("SHOPCOM_ACCESS_TEAM_DOMAIN")), "https://"), "/"),
		AccessAudience:     get("SHOPCOM_ACCESS_AUD"),
		ClientIPHeader:     get("SHOPCOM_CLIENT_IP_HEADER"),
	}
	port, err := readPort(get)
	if err != nil {
		errs = append(errs, err)
	}
	host := get("SHOPCOM_HOST")
	if host != "" && net.ParseIP(host) == nil {
		wrong("SHOPCOM_HOST must be an IP address, not %q", host)
	}
	c.Address = net.JoinHostPort(host, port)

	disabled := flag("SHOPCOM_ACCESS_DISABLED")
	switch {
	case disabled && (c.AccessTeam != "" || c.AccessAudience != ""):
		wrong("SHOPCOM_ACCESS_DISABLED=true contradicts SHOPCOM_ACCESS_TEAM_DOMAIN and SHOPCOM_ACCESS_AUD: set one or the other")
	case disabled:
	case c.AccessTeam == "" || c.AccessAudience == "":
		wrong("SHOPCOM_ACCESS_TEAM_DOMAIN and SHOPCOM_ACCESS_AUD are needed to check that requests come through Cloudflare Access. To run without it, set SHOPCOM_ACCESS_DISABLED=true instead")
	case !teamDomain.MatchString(c.AccessTeam):
		wrong("SHOPCOM_ACCESS_TEAM_DOMAIN must look like example.cloudflareaccess.com, not %q", c.AccessTeam)
	}
	switch {
	case c.ClientIPHeader == "":
	case !headerName.MatchString(c.ClientIPHeader):
		wrong("SHOPCOM_CLIENT_IP_HEADER must be the name of a header, such as X-Real-IP, not %q", c.ClientIPHeader)
	case !disabled:
		wrong("SHOPCOM_CLIENT_IP_HEADER is only for running without Cloudflare Access, which has a header of its own")
	}
	google := 0
	for _, v := range []string{c.GoogleClientID, c.GoogleClientSecret, c.GoogleEmail} {
		if v != "" {
			google++
		}
	}
	switch {
	case google == 0:
	case google < 3:
		wrong("SHOPCOM_GOOGLE_CLIENT_ID, SHOPCOM_GOOGLE_CLIENT_SECRET and SHOPCOM_GOOGLE_EMAIL belong together: set all three, or none to use a password")
	case !strings.HasSuffix(c.GoogleClientID, ".apps.googleusercontent.com"):
		wrong("SHOPCOM_GOOGLE_CLIENT_ID must end in .apps.googleusercontent.com")
	case !emailAddress.MatchString(c.GoogleEmail):
		wrong("SHOPCOM_GOOGLE_EMAIL must be one email address")
	}
	if c.PlainHTTP && !disabled {
		wrong("SHOPCOM_PLAIN_HTTP=true is for local use and needs SHOPCOM_ACCESS_DISABLED=true")
	}
	if c.UCPProfileURL != "" {
		if u, err := url.Parse(c.UCPProfileURL); err != nil || u.Scheme != "https" || u.Host == "" {
			wrong("SHOPCOM_UCP_PROFILE_URL must be an https address")
		} else if atGitHub.MatchString(u.Hostname()) {
			// The shop gets the address with every search.
			wrong("SHOPCOM_UCP_PROFILE_URL must not be at GitHub, since the address would tell the shop who you are")
		}
	}
	zone := or(get("TZ"), defaultZone)
	if c.Location, err = time.LoadLocation(zone); err != nil {
		wrong("TZ must be a time zone such as %s, not %q", defaultZone, zone)
	}
	return c, errors.Join(errs...)
}

func or(v, otherwise string) string {
	if v == "" {
		return otherwise
	}
	return v
}
