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
	// InitialPassword is used if the database has no password yet.
	InitialPassword string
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

// Port reads only the port, for the health check.
func Port(getenv func(string) string) (string, error) {
	port := or(getenv("SHOPCOM_PORT"), defaultPort)
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("SHOPCOM_PORT must be a port number, not %q", port)
	}
	return port, nil
}

// Load reads the configuration. The error names everything that is wrong, and never
// contains a password.
func Load(getenv func(string) string) (Config, error) {
	var errs []error
	wrong := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	flag := func(name string) bool {
		switch v := getenv(name); v {
		case "", "false":
		case "true":
			return true
		default:
			wrong("%s must be true or false, not %q", name, v)
		}
		return false
	}

	c := Config{
		Data:            or(getenv("SHOPCOM_DATA"), defaultData),
		InitialPassword: getenv("SHOPCOM_INITIAL_PASSWORD"),
		PlainHTTP:       flag("SHOPCOM_PLAIN_HTTP"),
		UCPProfileURL:   getenv("SHOPCOM_UCP_PROFILE_URL"),
		AccessTeam:      strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(getenv("SHOPCOM_ACCESS_TEAM_DOMAIN")), "https://"), "/"),
		AccessAudience:  getenv("SHOPCOM_ACCESS_AUD"),
	}
	port, err := Port(getenv)
	if err != nil {
		errs = append(errs, err)
	}
	host := getenv("SHOPCOM_HOST")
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
		wrong("SHOPCOM_ACCESS_TEAM_DOMAIN and SHOPCOM_ACCESS_AUD are needed to check that requests come through Cloudflare Access. For local use, set SHOPCOM_ACCESS_DISABLED=true instead")
	case !teamDomain.MatchString(c.AccessTeam):
		wrong("SHOPCOM_ACCESS_TEAM_DOMAIN must look like example.cloudflareaccess.com, not %q", c.AccessTeam)
	}
	if c.PlainHTTP && !disabled {
		wrong("SHOPCOM_PLAIN_HTTP=true is for local use and needs SHOPCOM_ACCESS_DISABLED=true")
	}
	if c.UCPProfileURL != "" {
		if u, err := url.Parse(c.UCPProfileURL); err != nil || u.Scheme != "https" || u.Host == "" {
			wrong("SHOPCOM_UCP_PROFILE_URL must be an https address")
		}
	}
	zone := or(getenv("TZ"), defaultZone)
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
