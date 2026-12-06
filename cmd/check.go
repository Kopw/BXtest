package cmd

import (
	"fmt"
	"os"

	"github.com/InazumaV/V2bX/conf"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/spf13/cobra"
)

var checkCommand = cobra.Command{
	Use:   "check",
	Short: "Validate the BXtest config and the mihomo YAML it references, without starting",
	Run: func(_ *cobra.Command, _ []string) {
		if err := checkConfig(config); err != nil {
			fmt.Println("check failed:", err)
			os.Exit(1)
		}
		fmt.Println("config ok")
	},
}

func init() {
	checkCommand.Flags().StringVarP(&config, "config", "c", "/etc/BXtest/config.json", "config file path")
	command.AddCommand(&checkCommand)
}

func checkConfig(path string) error {
	c := conf.New()
	if err := c.LoadFromPath(path); err != nil {
		return fmt.Errorf("load %s: %w", path, err)
	}
	for _, cc := range c.CoresConfig {
		if cc.MihomoConfig == nil {
			continue
		}
		C.SetHomeDir(cc.MihomoConfig.HomeDir)
		b, err := os.ReadFile(cc.MihomoConfig.ConfigPath)
		if err != nil {
			return err
		}
		if _, err := executor.ParseWithBytes(b); err != nil {
			return fmt.Errorf("parse %s: %w", cc.MihomoConfig.ConfigPath, err)
		}
	}
	return nil
}
