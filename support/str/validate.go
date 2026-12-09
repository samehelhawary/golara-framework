package str

import (
	"bytes"
	"net/netip"
	"regexp"
	"strings"
	"sync"

	"github.com/oklog/ulid/v2"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

// defaultURLProtocols is the scheme list IsURL accepts when none is given
// (the IANA registered schemes, as in the source).
const defaultURLProtocols = `aaa|aaas|about|acap|acct|acd|acr|adiumxtra|adt|afp|afs|aim|amss|android|appdata|apt|ark|attachment|aw|barion|beshare|bitcoin|bitcoincash|blob|bolo|browserext|calculator|callto|cap|cast|casts|chrome|chrome-extension|cid|coap|coap\+tcp|coap\+ws|coaps|coaps\+tcp|coaps\+ws|com-eventbrite-attendee|content|conti|crid|cvs|dab|data|dav|diaspora|dict|did|dis|dlna-playcontainer|dlna-playsingle|dns|dntp|dpp|drm|drop|dtn|dvb|ed2k|elsi|example|facetime|fax|feed|feedready|file|filesystem|finger|first-run-pen-experience|fish|fm|ftp|fuchsia-pkg|geo|gg|git|gizmoproject|go|gopher|graph|gtalk|h323|ham|hcap|hcp|http|https|hxxp|hxxps|hydrazone|iax|icap|icon|im|imap|info|iotdisco|ipn|ipp|ipps|irc|irc6|ircs|iris|iris\.beep|iris\.lwz|iris\.xpc|iris\.xpcs|isostore|itms|jabber|jar|jms|keyparc|lastfm|ldap|ldaps|leaptofrogans|lorawan|lvlt|magnet|mailserver|mailto|maps|market|message|mid|mms|modem|mongodb|moz|ms-access|ms-browser-extension|ms-calculator|ms-drive-to|ms-enrollment|ms-excel|ms-eyecontrolspeech|ms-gamebarservices|ms-gamingoverlay|ms-getoffice|ms-help|ms-infopath|ms-inputapp|ms-lockscreencomponent-config|ms-media-stream-id|ms-mixedrealitycapture|ms-mobileplans|ms-officeapp|ms-people|ms-project|ms-powerpoint|ms-publisher|ms-restoretabcompanion|ms-screenclip|ms-screensketch|ms-search|ms-search-repair|ms-secondary-screen-controller|ms-secondary-screen-setup|ms-settings|ms-settings-airplanemode|ms-settings-bluetooth|ms-settings-camera|ms-settings-cellular|ms-settings-cloudstorage|ms-settings-connectabledevices|ms-settings-displays-topology|ms-settings-emailandaccounts|ms-settings-language|ms-settings-location|ms-settings-lock|ms-settings-nfctransactions|ms-settings-notifications|ms-settings-power|ms-settings-privacy|ms-settings-proximity|ms-settings-screenrotation|ms-settings-wifi|ms-settings-workplace|ms-spd|ms-sttoverlay|ms-transit-to|ms-useractivityset|ms-virtualtouchpad|ms-visio|ms-walk-to|ms-whiteboard|ms-whiteboard-cmd|ms-word|msnim|msrp|msrps|mss|mtqp|mumble|mupdate|mvn|news|nfs|ni|nih|nntp|notes|ocf|oid|onenote|onenote-cmd|opaquelocktoken|openpgp4fpr|pack|palm|paparazzi|payto|pkcs11|platform|pop|pres|prospero|proxy|pwid|psyc|pttp|qb|query|redis|rediss|reload|res|resource|rmi|rsync|rtmfp|rtmp|rtsp|rtsps|rtspu|s3|secondlife|service|session|sftp|sgn|shttp|sieve|simpleledger|sip|sips|skype|smb|sms|smtp|snews|snmp|soap\.beep|soap\.beeps|soldat|spiffe|spotify|ssh|steam|stun|stuns|submit|svn|tag|teamspeak|tel|teliaeid|telnet|tftp|tg|things|thismessage|tip|tn3270|tool|ts3server|turn|turns|tv|udp|unreal|urn|ut2004|v-event|vemmi|ventrilo|videotex|vnc|view-source|wais|webcal|wpid|ws|wss|wtai|wyciwyg|xcon|xcon-userid|xfire|xmlrpc\.beep|xmlrpc\.beeps|xmpp|xri|ymsgr|z39\.50|z39\.50r|z39\.50s`

// urlPattern is derived from the URL validator of the Symfony Validator
// component (5.0.7), (c) Fabien Potencier, as used by the source. IPv6 hosts
// are matched loosely here and checked with net/netip.
const urlPattern = `(?i)^(PROTOCOLS)://` +
	`(((?:[_.\pL\pN-]|%[0-9A-Fa-f]{2})+:)?((?:[_.\pL\pN-]|%[0-9A-Fa-f]{2})+)@)?` +
	`(?:(?:(?:(?:[\pL\pN\pS\pM\-_]+\.)+(?:xn--[a-z0-9-]+|[\pL\pN\pM]+))|[a-z0-9\-_]+)\.?` +
	`|\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}` +
	`|\[([0-9a-f:.]+)\])` +
	`(:[0-9]+)?` +
	`(?:/(?:[\pL\pN\-._~!$&'()*+,;=:@]|%[0-9A-Fa-f]{2})*)*` +
	`(?:\?(?:[\pL\pN\-._~!$&'\[\]()*+,;=:@/?]|%[0-9A-Fa-f]{2})*)?` +
	`(?:#(?:[\pL\pN\-._~!$&'()*+,;=:@/?]|%[0-9A-Fa-f]{2})*)?$`

var defaultURLRegexp = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(strings.Replace(urlPattern, "PROTOCOLS", defaultURLProtocols, 1))
})

// ipv6Group is the index of the bracketed IPv6 capture in urlPattern.
const ipv6Group = 5

// IsURL reports whether value is a valid URL. protocols restricts the
// accepted schemes; each entry is used as a regular-expression alternative.
func IsURL(value string, protocols ...string) bool {
	re := defaultURLRegexp()

	if len(protocols) > 0 {
		var err error

		re, err = regexp.Compile(strings.Replace(urlPattern, "PROTOCOLS", strings.Join(protocols, "|"), 1))
		if err != nil {
			return false
		}
	}

	m := re.FindStringSubmatch(value)
	if m == nil {
		return false
	}

	if ip := m[ipv6Group]; ip != "" {
		addr, err := netip.ParseAddr(ip)

		return err == nil && addr.Is6()
	}

	return true
}

// UUIDMax selects the max UUID (all bits set) in IsUUIDVersion; version 0
// selects the nil UUID.
const UUIDMax = -1

// IsUUID reports whether value has the textual form of a UUID.
func IsUUID(value string) bool {
	if len(value) != 36 {
		return false
	}

	for i := 0; i < 36; i++ {
		c := value[i]

		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !isHex(c) {
				return false
			}
		}
	}

	return true
}

// IsUUIDVersion reports whether value is a UUID of the given version: 1–8
// for RFC 9562 versions, 0 for the nil UUID and UUIDMax for the max UUID.
func IsUUIDVersion(value string, version int) bool {
	if !IsUUID(value) {
		return false
	}

	hex := strings.ReplaceAll(value, "-", "")

	switch {
	case strings.Trim(hex, "0") == "":
		return version == 0
	case strings.Trim(strings.ToLower(hex), "f") == "":
		return version == UUIDMax
	}

	switch hex[16] {
	case '8', '9', 'a', 'b', 'A', 'B':
	default:
		return false
	}

	return int(hexValue(hex[12])) == version
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func hexValue(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}

// IsULID reports whether value is a valid ULID.
func IsULID(value string) bool {
	if len(value) != ulid.EncodedSize {
		return false
	}

	_, err := ulid.ParseStrict(value)

	return err == nil
}

// ---------------------------------------------------------------------------
// Markdown

var defaultMarkdown = sync.OnceValue(func() goldmark.Markdown {
	return newMarkdown(nil)
})

var defaultInlineMarkdown = sync.OnceValue(func() goldmark.Markdown {
	return newInlineMarkdown(nil)
})

func newMarkdown(extensions []goldmark.Extender) goldmark.Markdown {
	exts := append([]goldmark.Extender{extension.GFM}, extensions...)

	return goldmark.New(
		goldmark.WithExtensions(exts...),
		goldmark.WithRendererOptions(html.WithUnsafe()),
	)
}

func newInlineMarkdown(extensions []goldmark.Extender) goldmark.Markdown {
	exts := append([]goldmark.Extender{extension.Strikethrough, extension.Linkify}, extensions...)

	// Only the paragraph block parser is registered, so headings, lists and
	// other blocks stay literal text.
	p := parser.NewParser(
		parser.WithBlockParsers(util.Prioritized(parser.NewParagraphParser(), 1000)),
		parser.WithInlineParsers(parser.DefaultInlineParsers()...),
		parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
	)

	return goldmark.New(
		goldmark.WithParser(p),
		goldmark.WithExtensions(exts...),
		goldmark.WithRendererOptions(
			html.WithUnsafe(),
			renderer.WithNodeRenderers(util.Prioritized(inlineParagraphRenderer{}, 0)),
		),
	)
}

// inlineParagraphRenderer renders paragraphs without <p> tags, so inline
// Markdown produces inline HTML only.
type inlineParagraphRenderer struct{}

func (inlineParagraphRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindParagraph, func(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			if n.NextSibling() != nil {
				_ = w.WriteByte('\n')
			}
		}

		return ast.WalkContinue, nil
	})
}

// Markdown converts GitHub-flavoured Markdown to HTML. Raw HTML is passed
// through, as in the source's default configuration.
func Markdown(s string, extensions ...goldmark.Extender) (string, error) {
	md := defaultMarkdown()
	if len(extensions) > 0 {
		md = newMarkdown(extensions)
	}

	return convertMarkdown(md, s)
}

// InlineMarkdown converts inline Markdown (emphasis, links, code spans and
// so on) to HTML without block elements such as paragraphs.
func InlineMarkdown(s string, extensions ...goldmark.Extender) (string, error) {
	md := defaultInlineMarkdown()
	if len(extensions) > 0 {
		md = newInlineMarkdown(extensions)
	}

	out, err := convertMarkdown(md, s)
	if err != nil || out == "" {
		return out, err
	}

	return out + "\n", nil
}

func convertMarkdown(md goldmark.Markdown, s string) (string, error) {
	if s == "" {
		return "", nil
	}

	var buf bytes.Buffer
	if err := md.Convert([]byte(s), &buf); err != nil {
		return "", err
	}

	return buf.String(), nil
}
