package conf

import (
	"encoding/json"
)

type CoreConfig struct {
	Type            string           `json:"Type"`
	Name            string           `json:"Name"`
	MihomoConfig *MihomoConfig `json:"-"`
}

type _CoreConfig CoreConfig

func (c *CoreConfig) UnmarshalJSON(b []byte) error {
	err := json.Unmarshal(b, (*_CoreConfig)(c))
	if err != nil {
		return err
	}
	switch c.Type {
	case "mihomo":
		c.MihomoConfig = NewMihomoConfig()
		return json.Unmarshal(b, c.MihomoConfig)
	}
	return nil
}
