// Package config manages the CLI configuration file
// (~/.config/observepilot/config.yaml) through Viper.
package config

import (
	"os"
	"path/filepath"

	"github.com/spf13/viper"
)

// Config is the persisted CLI configuration.
type Config struct {
	APIURL  string `mapstructure:"api_url" yaml:"api_url"`
	Org     string `mapstructure:"org" yaml:"org"`
	Project string `mapstructure:"project" yaml:"project"`
	Output  string `mapstructure:"output" yaml:"output"`
	CAFile  string `mapstructure:"ca_file" yaml:"ca_file"`
}

// Dir returns the CLI config directory.
func Dir() string {
	if d := os.Getenv("OBSERVEPILOT_CONFIG_DIR"); d != "" {
		return d
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "observepilot")
}

// Load reads the config file and environment (OBSERVE_*).
func Load(file string) (*viper.Viper, Config, error) {
	v := viper.New()
	v.SetDefault("api_url", "http://localhost:8080")
	v.SetDefault("org", "")
	v.SetDefault("project", "")
	v.SetDefault("output", "table")
	v.SetDefault("ca_file", "")
	v.SetEnvPrefix("OBSERVE")
	v.AutomaticEnv()
	if file == "" {
		file = filepath.Join(Dir(), "config.yaml")
	}
	v.SetConfigFile(file)
	v.SetConfigType("yaml")
	if _, err := os.Stat(file); err == nil {
		if err := v.ReadInConfig(); err != nil {
			return v, Config{}, err
		}
	}
	var c Config
	err := v.Unmarshal(&c)
	return v, c, err
}

// Save writes the configuration file.
func Save(v *viper.Viper) error {
	if err := os.MkdirAll(filepath.Dir(v.ConfigFileUsed()), 0o700); err != nil {
		return err
	}
	return v.WriteConfigAs(v.ConfigFileUsed())
}
