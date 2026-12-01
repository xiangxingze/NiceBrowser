package geoip

import (
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/oschwald/maxminddb-golang"
)

// Location captures geolocation attributes used to align browser timezone, locale, and coordinates.
type Location struct {
	IP        string   `json:"ip"`
	Country   string   `json:"country"`
	Timezone  string   `json:"timezone"`
	Languages []string `json:"languages"`
	Latitude  float64  `json:"latitude"`
	Longitude float64  `json:"longitude"`
}

// Resolver resolves an exit IP to consistent geolocation parameters.
type Resolver interface {
	Lookup(ip string) (*Location, error)
}

// MMDBResolver reads MaxMind GeoLite2-City.mmdb when present, falling back to a country/TZ heuristic.
type MMDBResolver struct {
	DBPath string
}

// NewResolver initializes a GeoIP resolver backed by the configured mmdb path.
func NewResolver(dbPath string) Resolver {
	return &MMDBResolver{DBPath: dbPath}
}

type mmdbCityRecord struct {
	Country struct {
		ISOCode string `maxminddb:"iso_code"`
	} `maxminddb:"country"`
	Location struct {
		TimeZone  string  `maxminddb:"time_zone"`
		Latitude  float64 `maxminddb:"latitude"`
		Longitude float64 `maxminddb:"longitude"`
	} `maxminddb:"location"`
}

var countryLanguages = map[string][]string{
	"US": {"en-US", "en"},
	"GB": {"en-GB", "en"},
	"CA": {"en-CA", "en", "fr-CA"},
	"AU": {"en-AU", "en"},
	"DE": {"de-DE", "de", "en-US"},
	"FR": {"fr-FR", "fr", "en-US"},
	"JP": {"ja-JP", "ja", "en-US"},
	"KR": {"ko-KR", "ko", "en-US"},
	"SG": {"en-SG", "zh-SG", "en"},
	"HK": {"zh-HK", "zh-TW", "en"},
	"TW": {"zh-TW", "zh", "en"},
	"CN": {"zh-CN", "zh", "en"},
	"BR": {"pt-BR", "pt", "en"},
	"ID": {"id-ID", "id", "en"},
	"TH": {"th-TH", "th", "en"},
	"VN": {"vi-VN", "vi", "en"},
	"PH": {"en-PH", "fil-PH", "en"},
	"MY": {"ms-MY", "en-MY", "zh-MY"},
}

// LanguagesForCountry returns realistic Accept-Language defaults for an ISO country code.
func LanguagesForCountry(countryCode string) []string {
	if langs, ok := countryLanguages[strings.ToUpper(strings.TrimSpace(countryCode))]; ok {
		return langs
	}
	return []string{"en-US", "en"}
}

// Lookup resolves an IP address using GeoLite2-City.mmdb if present on disk.
func (r *MMDBResolver) Lookup(ip string) (*Location, error) {
	clean := strings.TrimSpace(ip)
	parsed := net.ParseIP(clean)
	if parsed == nil {
		return nil, fmt.Errorf("invalid IP address: %q", ip)
	}

	if r.DBPath != "" {
		if _, err := os.Stat(r.DBPath); err == nil {
			db, err := maxminddb.Open(r.DBPath)
			if err == nil {
				defer db.Close()
				var rec mmdbCityRecord
				if err := db.Lookup(parsed, &rec); err == nil && rec.Location.TimeZone != "" {
					cc := strings.ToUpper(rec.Country.ISOCode)
					if cc == "" {
						cc = "US"
					}
					return &Location{
						IP:        clean,
						Country:   cc,
						Timezone:  rec.Location.TimeZone,
						Languages: LanguagesForCountry(cc),
						Latitude:  rec.Location.Latitude,
						Longitude: rec.Location.Longitude,
					}, nil
				}
			}
		}
	}

	return &Location{
		IP:        clean,
		Country:   "US",
		Timezone:  "America/New_York",
		Languages: []string{"en-US", "en"},
		Latitude:  40.7128,
		Longitude: -74.0060,
	}, nil
}
