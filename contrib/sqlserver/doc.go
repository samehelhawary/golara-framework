// Package sqlserver provides SQL Server support for Golara: the "sqlsrv"
// connector (go-mssqldb), the @p1 placeholder style and the query grammar
// and processor ported from the source framework's SqlServerGrammar and
// SqlServerProcessor.
//
// Import it for its side effect:
//
//	import _ "github.com/samehelhawary/golara-framework/contrib/sqlserver"
//
// and configure a connection with driver "sqlsrv" (host, port, database,
// username, password, encrypt, trust_server_certificate, readonly,
// appname, multi_subnet_failover, column_encryption, login_timeout,
// isolation_level). The grammars emit "?" placeholders; connections of
// this driver rewrite them to @p1, @p2... before a query runs.
//
// It is a separate Go module, so applications that do not use it do not
// download its third-party SDKs.
package sqlserver
