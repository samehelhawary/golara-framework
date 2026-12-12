package sqlserver

import (
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
)

// DriverName is the driver name of SQL Server connections.
const DriverName = "sqlsrv"

func init() { Register() }

// Register registers SQL Server support under the "sqlsrv" driver: the
// connector, the @pN placeholder style, the query grammar and processor,
// and the schema grammar and dialect. Importing the package registers it,
// so a blank import is enough; Register is exported to restore the registration after a test
// replaced it. Register before opening connections: they read the
// placeholder style when they are created.
func Register() {
	database.RegisterConnector(DriverName, Connector)
	database.RegisterPlaceholders(DriverName, placeholders)
	query.RegisterGrammar(DriverName, Grammar{}, Processor{})
	schema.Register(DriverName, SchemaGrammar{}, SchemaDialect{})
}
