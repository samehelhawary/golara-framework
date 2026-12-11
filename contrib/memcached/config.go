package memcached

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/bradfitz/gomemcache/memcache"
)

// Server is one memcached server of a store, as in the source framework's
// servers list.
type Server struct {
	// Host is the host name or address, or the path of a unix socket.
	Host string
	// Port is the TCP port (11211 when 0; ignored for a unix socket).
	Port int
	// Weight is the server's share of the keys relative to the others
	// (1 when 0 or less).
	Weight int
}

// Config is the configuration of a memcached store.
type Config struct {
	// Servers are the memcached servers; 127.0.0.1:11211 when empty.
	Servers []Server
	// Prefix is put before every key.
	Prefix string
	// Timeout is the socket read/write timeout (gomemcache's 500ms when
	// 0). Config key "timeout", in milliseconds: a Go addition.
	Timeout time.Duration
	// MaxIdleConns is the number of idle connections kept per server
	// (gomemcache's 2 when 0). Config key "max_idle_conns": a Go addition.
	MaxIdleConns int
}

// ErrSASLUnsupported is returned for a store configured with SASL
// credentials: gomemcache speaks the text protocol, which has no SASL.
var ErrSASLUnsupported = errors.New("memcached: SASL authentication is not supported by the Go client")

// ConfigFrom reads a store's configuration: the source framework's
// servers, sasl, persistent_id and options keys, plus the Go keys
// "timeout" (milliseconds) and "max_idle_conns". persistent_id and
// options (libmemcached settings) have no Go counterpart and are ignored.
func ConfigFrom(cfg map[string]any) (Config, error) {
	var c Config
	if sasl := saslOf(cfg["sasl"]); len(sasl) == 2 {
		return c, ErrSASLUnsupported
	}
	switch list := cfg["servers"].(type) {
	case nil:
	case []any:
		for i, s := range list {
			m, ok := s.(map[string]any)
			if !ok {
				return c, fmt.Errorf("memcached: server %d is not a map", i)
			}
			c.Servers = append(c.Servers, serverOf(m))
		}
	case []map[string]any:
		for _, m := range list {
			c.Servers = append(c.Servers, serverOf(m))
		}
	default:
		return c, fmt.Errorf("memcached: servers must be a list, got %T", list)
	}
	if p, ok := cfg["prefix"]; ok && p != nil {
		c.Prefix = fmt.Sprint(p)
	}
	if ms := intOf(cfg["timeout"]); ms > 0 {
		c.Timeout = time.Duration(ms) * time.Millisecond
	}
	c.MaxIdleConns = intOf(cfg["max_idle_conns"])
	return c, nil
}

// saslOf is array_filter($config['sasl'] ?? []): the non-empty values.
func saslOf(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, s := range x {
			if s != nil && fmt.Sprint(s) != "" {
				out = append(out, fmt.Sprint(s))
			}
		}
	case []string:
		for _, s := range x {
			if s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func serverOf(m map[string]any) Server {
	s := Server{Port: intOf(m["port"]), Weight: intOf(m["weight"])}
	if h, ok := m["host"]; ok && h != nil {
		s.Host = fmt.Sprint(h)
	}
	return s
}

func intOf(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}

// addresses returns the servers' addresses, each repeated weight times:
// gomemcache picks a server by hashing the key over the list, so a
// repeated address takes a proportional share of the keys. Weights are
// divided by their greatest common divisor first (100/100 becomes 1/1).
func (c Config) addresses() []string {
	servers := c.Servers
	if len(servers) == 0 {
		servers = []Server{{Host: "127.0.0.1"}}
	}
	g := 0
	for _, s := range servers {
		g = gcd(g, max(s.Weight, 1))
	}
	var out []string
	for _, s := range servers {
		addr := s.Host
		if addr == "" {
			addr = "127.0.0.1"
		}
		if !isSocket(addr) {
			port := s.Port
			if port <= 0 {
				port = 11211
			}
			addr = net.JoinHostPort(addr, strconv.Itoa(port))
		}
		for range max(s.Weight, 1) / g {
			out = append(out, addr)
		}
	}
	return out
}

func isSocket(addr string) bool { return len(addr) > 0 && addr[0] == '/' }

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// NewClient connects a gomemcache client to the configured servers: the
// source framework's MemcachedConnector::connect.
func NewClient(c Config) (*memcache.Client, error) {
	ss := new(memcache.ServerList)
	if err := ss.SetServers(c.addresses()...); err != nil {
		return nil, fmt.Errorf("memcached: %w", err)
	}
	cl := memcache.NewFromSelector(ss)
	cl.Timeout = c.Timeout
	cl.MaxIdleConns = c.MaxIdleConns
	return cl, nil
}
