// Package worlddata loads Excel-generated world protobuf data tables.
package worlddata

import (
	"fmt"
	"os"

	"github.com/gogo/protobuf/proto"
)

func load(path string, msg proto.Message) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return fmt.Errorf("empty data file")
	}
	if err := proto.Unmarshal(data, msg); err != nil {
		return fmt.Errorf("decode protobuf: %w", err)
	}
	return nil
}
