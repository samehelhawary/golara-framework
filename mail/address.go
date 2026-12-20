package mail

import (
	"errors"
	"fmt"
	netmail "net/mail"
	"strings"
)

// Address is an e-mail address with an optional display name (the
// source framework's Illuminate\Mail\Mailables\Address).
type Address struct {
	Address string `json:"address"`
	Name    string `json:"name,omitempty"`
}

// Addr returns the address with an optional name.
func Addr(address string, name ...string) Address {
	a := Address{Address: address}
	if len(name) > 0 {
		a.Name = name[0]
	}
	return a
}

// String formats the address for a header: "Name <a@b.c>" or "a@b.c".
func (a Address) String() string {
	if a.Name == "" {
		return a.Address
	}
	return (&netmail.Address{Name: a.Name, Address: a.Address}).String()
}

// Is reports whether a is address (compared case-insensitively) and, when
// name is given, has that name: the source framework's hasTo checks.
func (a Address) Is(address string, name ...string) bool {
	if !strings.EqualFold(a.Address, address) {
		return false
	}
	return len(name) == 0 || name[0] == "" || a.Name == name[0]
}

// Recipient is a value mail can be addressed to, such as a user model
// (the source framework reads its email and name properties).
type Recipient interface {
	MailAddress() Address
}

// LocalePreferrer is a recipient with a preferred locale (the source
// framework's HasLocalePreference): mail to it alone renders in that
// locale.
type LocalePreferrer interface {
	PreferredLocale() string
}

// ErrInvalidRecipient is returned (wrapped) for a recipient of an
// unsupported type.
var ErrInvalidRecipient = errors.New("mail: invalid recipient")

// Addresses converts recipients to addresses: strings (parsed with
// net/mail, so "Name <a@b.c>" works), Address, *Address, []string,
// []Address, Recipient values and slices of them.
func Addresses(recipients ...any) ([]Address, error) {
	var out []Address
	for _, r := range recipients {
		switch v := r.(type) {
		case nil:
		case string:
			a, err := ParseAddress(v)
			if err != nil {
				return nil, err
			}
			out = append(out, a)
		case Address:
			out = append(out, v)
		case *Address:
			if v != nil {
				out = append(out, *v)
			}
		case Recipient:
			out = append(out, v.MailAddress())
		case []string:
			for _, s := range v {
				a, err := ParseAddress(s)
				if err != nil {
					return nil, err
				}
				out = append(out, a)
			}
		case []Address:
			out = append(out, v...)
		case []Recipient:
			for _, x := range v {
				out = append(out, x.MailAddress())
			}
		case []any:
			more, err := Addresses(v...)
			if err != nil {
				return nil, err
			}
			out = append(out, more...)
		default:
			return nil, fmt.Errorf("%w: %T (use an address, or give the type a MailAddress() mail.Address method)", ErrInvalidRecipient, r)
		}
	}
	return out, nil
}

// ParseAddress parses "a@b.c" or "Name <a@b.c>". A string net/mail
// rejects is kept as the bare address, as the source framework passes it
// on to the transport.
func ParseAddress(s string) (Address, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Address{}, fmt.Errorf("%w: empty address", ErrInvalidRecipient)
	}
	if strings.ContainsAny(s, "\r\n") {
		return Address{}, fmt.Errorf("%w: %q contains a line break", ErrInvalidRecipient, s)
	}
	if a, err := netmail.ParseAddress(s); err == nil {
		return Address{Address: a.Address, Name: a.Name}, nil
	}
	return Address{Address: s}, nil
}

func hasAddress(list []Address, address string, name ...string) bool {
	for _, a := range list {
		if a.Is(address, name...) {
			return true
		}
	}
	return false
}
