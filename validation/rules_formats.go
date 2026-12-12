package validation

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/support/str"
)

// DNSResolver looks up the records the active_url and email:dns rules
// check. net.DefaultResolver implements it; tests replace it with a fake
// through SetDNSResolver (the source framework's
// Validator::$fakeDnsLookups).
type DNSResolver interface {
	LookupHost(ctx context.Context, host string) ([]string, error)
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
}

var (
	resolverMu sync.RWMutex
	resolver   DNSResolver = net.DefaultResolver
)

// SetResolver is SetDNSResolver.
//
// Deprecated: use SetDNSResolver. SetResolver will be removed in 1.0.
func SetResolver(r DNSResolver) DNSResolver { return SetDNSResolver(r) }

// SetDNSResolver replaces the DNS resolver and returns the previous one.
// It is process-wide: tests that use it must not run in parallel.
func SetDNSResolver(r DNSResolver) DNSResolver {
	resolverMu.Lock()
	defer resolverMu.Unlock()
	prev := resolver
	resolver = r
	return prev
}

func currentResolver() DNSResolver {
	resolverMu.RLock()
	defer resolverMu.RUnlock()
	return resolver
}

func init() {
	registerRule(ruleDef{Name: "email", Fn: ruleEmail, MaxArgs: -1, Prepare: prepareEmail})
	registerRule(ruleDef{Name: "url", Fn: ruleURL, MaxArgs: -1})
	registerRule(ruleDef{Name: "active_url", Fn: ruleActiveURL})
	registerRule(ruleDef{Name: "uuid", Fn: ruleUUID, MaxArgs: 1, Prepare: prepareUUID})
	registerRule(ruleDef{Name: "ulid", Fn: func(v *Value, _ *Params) bool {
		s, ok := v.Value.(string)
		return ok && str.IsULID(s)
	}})
	registerRule(ruleDef{Name: "ip", Fn: ipRule(func(a netip.Addr) bool { return true })})
	registerRule(ruleDef{Name: "ipv4", Fn: ipRule(netip.Addr.Is4)})
	registerRule(ruleDef{Name: "ipv6", Fn: ipRule(netip.Addr.Is6)})
	registerRule(ruleDef{Name: "mac_address", Fn: func(v *Value, _ *Params) bool {
		s, ok := v.Value.(string)
		return ok && macRe.MatchString(s)
	}})
	registerRule(ruleDef{Name: "timezone", Fn: ruleTimezone, MaxArgs: 2, Prepare: prepareTimezone})
}

// --- email -----------------------------------------------------------------

type emailModes struct{ rfc, strict, dns, spoof, filter, filterUnicode bool }

func prepareEmail(args []string) (any, error) {
	var m emailModes
	for _, a := range args {
		switch strings.TrimSpace(a) {
		case "rfc":
			m.rfc = true
		case "strict":
			m.strict = true
		case "dns":
			m.dns = true
		case "spoof":
			m.spoof = true
		case "filter":
			m.filter = true
		case "filter_unicode":
			m.filterUnicode = true
		default:
			return nil, fmt.Errorf("unknown email validation %q", a)
		}
	}
	if !m.strict && !m.dns && !m.spoof && !m.filter && !m.filterUnicode {
		m.rfc = true
	}
	return m, nil
}

// Source: ValidatesAttributes::validateEmail
func ruleEmail(v *Value, p *Params) bool {
	var s string
	switch t := v.Value.(type) {
	case string:
		s = t
	case fmt.Stringer:
		s = t.String()
	default:
		return false
	}
	if len(s) > 254 || strings.ContainsAny(s, "\r\n") {
		return false
	}
	m, ok := p.State.(emailModes)
	if !ok {
		st, err := prepareEmail(p.Args)
		if err != nil {
			return false
		}
		m = st.(emailModes)
	}
	if m.rfc && !validRFCEmail(s, false) {
		return false
	}
	if m.strict && !validRFCEmail(s, true) {
		return false
	}
	if m.filter && !validFilterEmail(s, false) {
		return false
	}
	if m.filterUnicode && !validFilterEmail(s, true) {
		return false
	}
	if m.spoof && !validSpoofEmail(s) {
		return false
	}
	if m.dns && !validDNSEmail(v.Context(), s) {
		return false
	}
	return true
}

// validRFCEmail checks the RFC 5322 address syntax the source framework's
// RFCValidation accepts. With strict, constructs that only produce RFC
// warnings fail too (surrounding whitespace, quoted local parts, address
// literals), as NoRFCWarningsValidation does.
func validRFCEmail(s string, strict bool) bool {
	if !utf8.ValidString(s) {
		return false
	}
	if t := strings.Trim(s, " \t"); t != s {
		if strict {
			return false
		}
		s = t
	}
	at := strings.LastIndexByte(s, '@')
	if at <= 0 || at == len(s)-1 {
		return false
	}
	local, domain := s[:at], s[at+1:]
	if len(local) > 64 {
		return false
	}
	if strings.HasPrefix(local, `"`) {
		if strict || !validQuotedLocal(local) {
			return false
		}
	} else if !validDotAtom(local, true) {
		return false
	}
	if strings.HasPrefix(domain, "[") {
		return !strict && validAddressLiteral(domain)
	}
	return validDomain(domain, true)
}

// atext are the ASCII characters allowed in an unquoted local part.
const atext = "!#$%&'*+-/=?^_`{|}~"

func validDotAtom(s string, unicodeOK bool) bool {
	if s == "" {
		return false
	}
	for part := range strings.SplitSeq(s, ".") {
		if part == "" {
			return false
		}
		for _, r := range part {
			switch {
			case r < utf8.RuneSelf && (isAlnum(byte(r)) || strings.ContainsRune(atext, r)):
			case r >= utf8.RuneSelf && unicodeOK && !unicode.IsSpace(r) && !unicode.IsControl(r):
			default:
				return false
			}
		}
	}
	return true
}

func validQuotedLocal(s string) bool {
	if len(s) < 2 || !strings.HasSuffix(s, `"`) {
		return false
	}
	body := s[1 : len(s)-1]
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case c == '\\':
			if i+1 >= len(body) {
				return false
			}
			i++
		case c == '"':
			return false
		case c < 0x20 && c != '\t':
			return false
		}
	}
	return true
}

func validAddressLiteral(s string) bool {
	if !strings.HasSuffix(s, "]") {
		return false
	}
	inner := s[1 : len(s)-1]
	if rest, ok := strings.CutPrefix(inner, "IPv6:"); ok {
		a, err := netip.ParseAddr(rest)
		return err == nil && a.Is6() && a.Zone() == ""
	}
	a, err := netip.ParseAddr(inner)
	return err == nil && a.Is4()
}

// validDomain checks a host name: labels of letters, digits and hyphens
// (any script when unicodeOK), not starting or ending with a hyphen, at
// most 63 bytes each and 253 in all.
func validDomain(s string, unicodeOK bool) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	s = strings.TrimSuffix(s, ".")
	for label := range strings.SplitSeq(s, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			switch {
			case r < utf8.RuneSelf && (isAlnum(byte(r)) || r == '-'):
			case r >= utf8.RuneSelf && unicodeOK && (unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)):
			default:
				return false
			}
		}
	}
	return true
}

var (
	filterLabelRe = regexp.MustCompile(`(?i)^(?:xn--)?[a-z0-9]+(?:-+[a-z0-9]+)*$`)
	filterTLDRe   = regexp.MustCompile(`(?i)^(?:[a-z][a-z0-9]*|xn--[a-z0-9]+)(?:-+[a-z0-9]+)*$`)
)

// validFilterEmail is PHP's filter_var(FILTER_VALIDATE_EMAIL), with
// FILTER_FLAG_EMAIL_UNICODE when unicodeOK: an ASCII domain with at least
// two labels (or an address literal), and an ASCII (or, with the flag,
// UTF-8) local part.
func validFilterEmail(s string, unicodeOK bool) bool {
	at := strings.LastIndexByte(s, '@')
	if at <= 0 || at == len(s)-1 || at > 64 {
		return false
	}
	local, domain := s[:at], s[at+1:]
	if strings.HasPrefix(local, `"`) {
		if !validQuotedLocal(local) || strings.ContainsAny(local, " \t") {
			return false
		}
	} else if !validDotAtom(local, unicodeOK) {
		return false
	}
	if strings.HasPrefix(domain, "[") {
		return validAddressLiteral(domain)
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return false
	}
	for i, l := range labels {
		if len(l) >= 64 {
			return false
		}
		re := filterLabelRe
		if i == len(labels)-1 {
			re = filterTLDRe
		}
		if !re.MatchString(l) {
			return false
		}
	}
	return true
}

// validSpoofEmail rejects addresses that mix writing systems, the gist of
// the source framework's SpoofCheckValidation (ICU spoof checker).
func validSpoofEmail(s string) bool {
	var script *unicode.RangeTable
	for _, r := range s {
		if unicode.In(r, unicode.Cf) {
			return false // invisible formatting characters
		}
		if r < utf8.RuneSelf || unicode.Is(unicode.Common, r) || unicode.Is(unicode.Inherited, r) {
			if unicode.IsLetter(r) && r < utf8.RuneSelf {
				if script != nil && script != unicode.Latin {
					return false
				}
				script = unicode.Latin
			}
			continue
		}
		var found *unicode.RangeTable
		for _, t := range spoofScripts {
			if unicode.Is(t, r) {
				found = t
				break
			}
		}
		if found == nil {
			continue
		}
		if script != nil && script != found {
			return false
		}
		script = found
	}
	return true
}

var spoofScripts = []*unicode.RangeTable{
	unicode.Latin, unicode.Cyrillic, unicode.Greek, unicode.Armenian, unicode.Hebrew,
	unicode.Arabic, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul,
	unicode.Thai, unicode.Devanagari, unicode.Georgian, unicode.Cherokee,
}

// validDNSEmail checks that the domain has MX records, or A/AAAA records
// as a fallback, like the source framework's DNSCheckValidation.
func validDNSEmail(ctx context.Context, s string) bool {
	at := strings.LastIndexByte(s, '@')
	if at < 0 {
		return false
	}
	domain := strings.Trim(s[at+1:], "[] ")
	if domain == "" {
		return false
	}
	r := currentResolver()
	if mx, err := r.LookupMX(ctx, domain); err == nil && len(mx) > 0 {
		for _, m := range mx {
			if m.Host != "." && m.Host != "" {
				return true
			}
		}
		return false // a null MX (RFC 7505) accepts no mail
	}
	hosts, err := r.LookupHost(ctx, domain)
	return err == nil && len(hosts) > 0
}

// --- url, active_url, uuid, ip, mac, timezone -------------------------------

// Source: ValidatesAttributes::validateUrl (Str::isUrl)
func ruleURL(v *Value, p *Params) bool {
	s, ok := v.Value.(string)
	return ok && str.IsURL(s, p.Args...)
}

// Source: ValidatesAttributes::validateActiveUrl
func ruleActiveURL(v *Value, _ *Params) bool {
	s, ok := v.Value.(string)
	if !ok {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return false
	}
	hosts, err := currentResolver().LookupHost(v.Context(), u.Hostname())
	return err == nil && len(hosts) > 0
}

func prepareUUID(args []string) (any, error) {
	if len(args) == 0 {
		return nil, nil //nolint:nilnil // no version: any UUID
	}
	a := strings.TrimSpace(args[0])
	if a == "max" {
		return str.UUIDMax, nil
	}
	n, ok := argInt(a)
	if !ok || n < 0 || n > 8 {
		return nil, fmt.Errorf("invalid uuid version %q", a)
	}
	return n, nil
}

// Source: ValidatesAttributes::validateUuid
func ruleUUID(v *Value, p *Params) bool {
	s, ok := v.Value.(string)
	if !ok {
		return false
	}
	if len(p.Args) == 0 {
		return str.IsUUID(s)
	}
	version, isInt := p.State.(int)
	if !isInt {
		st, err := prepareUUID(p.Args)
		if err != nil {
			return false
		}
		version = st.(int)
	}
	return str.IsUUIDVersion(s, version)
}

// ipRule is filter_var(FILTER_VALIDATE_IP) with the v4/v6 flags: no zones,
// no leading zeros in IPv4.
func ipRule(kind func(netip.Addr) bool) StringRuleFunc {
	return func(v *Value, _ *Params) bool {
		s, ok := v.Value.(string)
		if !ok {
			return false
		}
		a, err := netip.ParseAddr(s)
		return err == nil && a.Zone() == "" && kind(a)
	}
}

var macRe = regexp.MustCompile(`(?i)^(?:[0-9a-f]{2}(?::[0-9a-f]{2}){5}|[0-9a-f]{2}(?:-[0-9a-f]{2}){5}|[0-9a-f]{4}(?:\.[0-9a-f]{4}){2})$`)

// timezoneGroups maps the DateTimeZone group constants to identifier
// prefixes.
var timezoneGroups = map[string]string{
	"AFRICA": "Africa/", "AMERICA": "America/", "ANTARCTICA": "Antarctica/", "ARCTIC": "Arctic/",
	"ASIA": "Asia/", "ATLANTIC": "Atlantic/", "AUSTRALIA": "Australia/", "EUROPE": "Europe/",
	"INDIAN": "Indian/", "PACIFIC": "Pacific/", "UTC": "UTC",
}

func prepareTimezone(args []string) (any, error) {
	group := "ALL"
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		group = strings.ToUpper(strings.TrimSpace(args[0]))
	}
	set := map[string]struct{}{}
	add := func(zs []string) {
		for _, z := range zs {
			set[z] = struct{}{}
		}
	}
	switch group {
	case "ALL":
		add(timezonesAll)
	case "ALL_WITH_BC":
		add(timezonesAll)
		add(timezonesBackward)
	case "PER_COUNTRY":
		if len(args) < 2 {
			return nil, fmt.Errorf("timezone:per_country needs a country code")
		}
		add(timezonesByCountry[strings.ToUpper(strings.TrimSpace(args[1]))])
	default:
		prefix, ok := timezoneGroups[group]
		if !ok {
			return nil, fmt.Errorf("unknown timezone group %q", args[0])
		}
		for _, z := range timezonesAll {
			if z == prefix || (strings.HasSuffix(prefix, "/") && strings.HasPrefix(z, prefix)) {
				set[z] = struct{}{}
			}
		}
	}
	return set, nil
}

// Source: ValidatesAttributes::validateTimezone
func ruleTimezone(v *Value, p *Params) bool {
	s, ok := v.Value.(string)
	if !ok {
		return false
	}
	set, ok := p.State.(map[string]struct{})
	if !ok {
		st, err := prepareTimezone(p.Args)
		if err != nil {
			return false
		}
		set = st.(map[string]struct{})
	}
	_, found := set[s]
	return found
}

// TimezoneIdentifiers returns the identifiers the timezone rule accepts by
// default (PHP's timezone_identifiers_list).
func TimezoneIdentifiers() []string { return slices.Clone(timezonesAll) }
