package main

import (
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"

	"app/resources"
	"app/routes"
)

func main() {
	laravel.Run(laravel.Options{
		Routes:  laravel.Routes{Bare: routes.Bare, Web: routes.Web},
		Views:   resources.Views,
		Drivers: []db.Driver{postgres.Driver},
	})
}
