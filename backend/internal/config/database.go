// Parses and validates database configuration.
package config

import (
	"fmt"
	"os"
	"strings"
	"time"
)

type Database struct {
	URL                   string
	ConnectTimeout        time.Duration
	MaxConnections        int32
	MinConnections        int32
	MaxConnectionLifetime time.Duration
}

func parseDatabaseConfig(raw fileConfig) (Database, error) {
	url := strings.TrimSpace(os.Getenv(envDatabaseURL))
	if url == "" {
		return Database{}, fmt.Errorf("environment variable %q must not be empty", envDatabaseURL)
	}

	connectTimeout, err := parseDuration("database.connectTimeout", raw.Database.ConnectTimeout)
	if err != nil {
		return Database{}, err
	}
	maxConnectionLifetime, err := parseDuration("database.maxConnectionLifetime", raw.Database.MaxConnectionLifetime)
	if err != nil {
		return Database{}, err
	}
	if raw.Database.MaxConnections <= 0 {
		return Database{}, fmt.Errorf("database.maxConnections must be greater than zero")
	}
	if raw.Database.MinConnections < 0 {
		return Database{}, fmt.Errorf("database.minConnections must not be negative")
	}
	if raw.Database.MinConnections > raw.Database.MaxConnections {
		return Database{}, fmt.Errorf("database.minConnections must not exceed database.maxConnections")
	}

	return Database{
		URL:                   url,
		ConnectTimeout:        connectTimeout,
		MaxConnections:        raw.Database.MaxConnections,
		MinConnections:        raw.Database.MinConnections,
		MaxConnectionLifetime: maxConnectionLifetime,
	}, nil
}

// ComponentDatabase is the address that one component signs in to the database with, the
// variable that holds it, and the role whose rights the component has.
type ComponentDatabase struct {
	Variable string
	Role     string
	URL      string
}

// ComponentDatabases returns the addresses that are set, for the migration, which creates
// their logins. A component finds its own address in DATABASE_URL.
func ComponentDatabases() ([]ComponentDatabase, error) {
	var found []ComponentDatabase
	for _, component := range []ComponentDatabase{
		{Variable: envAPIDatabaseURL, Role: "battlefield_api"},
		{Variable: envEngineDatabaseURL, Role: "battlefield_engine"},
		{Variable: envAIGatewayDatabaseURL, Role: "battlefield_ai_gateway"},
	} {
		component.URL = strings.TrimSpace(os.Getenv(component.Variable))
		if component.URL == "" {
			continue
		}
		// The migration would create a login with a password that is published in .env.example.
		if strings.Contains(component.URL, ":"+exampleSecretPlaceholder) {
			return nil, fmt.Errorf("environment variable %q must not use the password of .env.example", component.Variable)
		}
		found = append(found, component)
	}
	return found, nil
}
