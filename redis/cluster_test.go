package redis

import (
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// Source: RedisManagerExtensionTest::testParseConnectionConfigurationForCluster,
// RedisConnectorTest (cluster cases): the nodes are parsed one by one and
// the client settings merge options, clusters.options and the cluster's
// own options in that order.
func TestParseClusterConfig(t *testing.T) {
	cfg, err := ParseConfig(map[string]any{
		"options": map[string]any{"cluster": "redis", "prefix": "app-", "timeout": 2},
		"clusters": map[string]any{
			"options": map[string]any{"prefix": "cluster-", "read_timeout": 3},
			"default": []any{
				map[string]any{"host": "10.0.0.1", "port": 7000, "password": "secret"},
				"redis://10.0.0.2:7001",
			},
			"own": map[string]any{
				"options": map[string]any{"prefix": "own-"},
				"0":       map[string]any{"url": "rediss://u:p@node.example:7002"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Clusters) != 2 || len(cfg.Connections) != 0 {
		t.Fatalf("clusters = %+v, connections = %+v", cfg.Clusters, cfg.Connections)
	}
	d := cfg.Clusters["default"]
	if strings.Join(d.Addrs, ",") != "10.0.0.1:7000,10.0.0.2:7001" || len(d.Nodes) != 2 {
		t.Errorf("addrs = %v", d.Addrs)
	}
	c := d.Client
	if c.Prefix != "cluster-" || c.Password != "secret" || c.Timeout != 2*time.Second || c.ReadTimeout != 3*time.Second {
		t.Errorf("client = %+v", c)
	}
	o := cfg.Clusters["own"].Client
	if o.Prefix != "own-" || o.Scheme != "tls" || o.Username != "u" || o.Password != "p" {
		t.Errorf("own client = %+v", o)
	}

	for name, raw := range map[string]map[string]any{
		"not a list": {"clusters": map[string]any{"c": 5}},
		"bad node":   {"clusters": map[string]any{"c": []any{5}}},
		"bad url":    {"clusters": map[string]any{"c": []any{"ftp://x"}}},
		"no nodes":   {"clusters": map[string]any{"c": map[string]any{"options": map[string]any{}}}},
		"bad option": {"clusters": map[string]any{"c": []any{map[string]any{}}, "options": map[string]any{"timeout": "x"}}},
	} {
		if _, err := ParseConfig(raw); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// Sentinel connections (predis replication: sentinel) resolve their
// sentinels, service and credentials, and open a failover client.
func TestParseSentinelConfig(t *testing.T) {
	cfg, err := ParseConfig(map[string]any{
		"options": map[string]any{"replication": "sentinel", "service": "primary", "sentinel_password": "sp"},
		"default": []any{"tcp://10.0.0.1:26379", "10.0.0.2:26380", map[string]any{"host": "10.0.0.3"}},
		"own": map[string]any{
			"sentinels": []any{"redis://s.example"},
			"password":  "master",
			"options":   map[string]any{"service": ""},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	d := cfg.Connections["default"]
	if strings.Join(d.Sentinels, ",") != "10.0.0.1:26379,10.0.0.2:26380,10.0.0.3:26379" || d.Service != "primary" || d.SentinelPassword != "sp" {
		t.Errorf("default = %+v", d)
	}
	o := cfg.Connections["own"]
	if strings.Join(o.Sentinels, ",") != "s.example:26379" || o.Service != "mymaster" || o.Password != "master" {
		t.Errorf("own = %+v", o)
	}
	client, err := Connect(d)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	if _, ok := client.(*goredis.Client); !ok {
		t.Errorf("client = %T", client)
	}

	for name, raw := range map[string]map[string]any{
		"no sentinels":    {"c": map[string]any{"options": map[string]any{"replication": "sentinel"}}},
		"bad replication": {"c": map[string]any{"sentinels": []any{"h:1"}, "options": map[string]any{"replication": "predis"}}},
		"bad sentinel":    {"c": map[string]any{"sentinels": []any{5}}},
		"bad url":         {"c": map[string]any{"sentinels": []any{"ftp://h"}}},
	} {
		if _, err := ParseConfig(raw); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// Source: RedisManagerExtensionTest::testUsingCustomRedisConnectorWithRedisClusterInstance:
// a cluster name opens through the cluster connector, which can be
// replaced; connections win over clusters of the same name.
func TestManagerClusters(t *testing.T) {
	cfg, err := ParseConfig(map[string]any{
		"default":  map[string]any{"host": "127.0.0.1"},
		"clusters": map[string]any{"default": []any{"127.0.0.1:7000"}, "c": []any{map[string]any{"host": "127.0.0.1", "port": 7000}}},
		"options":  map[string]any{"prefix": "p-"},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(cfg)
	defer func() { _ = m.Close() }()
	c, err := m.Connection("c")
	if err != nil {
		t.Fatal(err)
	}
	if !c.IsCluster() || c.Prefix() != "p-" {
		t.Errorf("cluster conn: cluster=%v prefix=%q", c.IsCluster(), c.Prefix())
	}
	if d, _ := m.Connection(); d.IsCluster() {
		t.Error("connection named like a cluster opened the cluster")
	}
	var seen ClusterConfig
	m.SetClusterConnector(func(cc ClusterConfig) (goredis.UniversalClient, error) {
		seen = cc
		return goredis.NewClusterClient(&goredis.ClusterOptions{Addrs: cc.Addrs}), nil
	})
	_ = m.Purge("c")
	if _, err := m.Connection("c"); err != nil || seen.Name != "c" {
		t.Errorf("custom cluster connector: %v %+v", err, seen)
	}

	// TLS clusters verify the first node's name.
	tlsCfg, err := ParseConfig(map[string]any{"clusters": map[string]any{"t": []any{"rediss://n1.example:7000"}}})
	if err != nil {
		t.Fatal(err)
	}
	client, err := ConnectCluster(tlsCfg.Clusters["t"])
	if err != nil {
		t.Fatal(err)
	}
	cc, ok := client.(*goredis.ClusterClient)
	if !ok || cc.Options().TLSConfig == nil || cc.Options().TLSConfig.ServerName != "n1.example" {
		t.Errorf("tls cluster client = %T", client)
	}
	_ = client.Close()
	bad := tlsCfg.Clusters["t"]
	bad.Client.Scheme = "udp"
	if _, err := ConnectCluster(bad); err == nil {
		t.Error("bad scheme accepted")
	}
	if _, err := Connect(ConnectionConfig{Scheme: "udp", Sentinels: []string{"h:1"}}); err == nil {
		t.Error("bad sentinel scheme accepted")
	}
}

// Source: ConcurrencyLimiterTest: on a cluster the slot keys share a hash
// tag; a name with its own tag is used as is, plain connections never
// wrap.
func TestConcurrencyLimiterSlots(t *testing.T) {
	cluster := NewConn("c", "", goredis.NewClusterClient(&goredis.ClusterOptions{Addrs: []string{"127.0.0.1:7000"}}))
	plain := NewConn("p", "", goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1"}))
	defer func() { _ = cluster.Close(); _ = plain.Close() }()
	cases := []struct {
		conn *Conn
		name string
		want string
	}{
		{cluster, "mylock", "{mylock}1,{mylock}2"},       // testAcquireUsesHashTagsOnPhpRedisClusterConnection
		{plain, "mylock", "mylock1,mylock2"},             // testAcquireUsesPlainKeysOnNonClusterConnection
		{cluster, "{mylock}", "{mylock}1,{mylock}2"},     // testAcquireDoesNotDoubleWrapPreExistingHashTags
		{cluster, "my{lock", "{my{lock}1,{my{lock}2"},    // testAcquireWrapsUnmatchedBraceOnCluster
		{cluster, "my{}lock", "{my{}lock}1,{my{}lock}2"}, // testAcquireWrapsEmptyBracesOnCluster
		{plain, "{mylock}", "{mylock}1,{mylock}2"},       // plain keys keep their braces
	}
	for _, tc := range cases {
		got := strings.Join(NewConcurrencyLimiter(tc.conn, tc.name, 2, time.Minute).Slots(), ",")
		if got != tc.want {
			t.Errorf("%s (cluster %v): slots = %s, want %s", tc.name, tc.conn.IsCluster(), got, tc.want)
		}
	}
}
