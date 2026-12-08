// Package gamedata loads Excel-generated protobuf data tables.
package gamedata

import (
	"fmt"
	"os"

	"github.com/gogo/protobuf/proto"

	"github.com/zhenhuasu/mgame/gamedata/pb"
)

// LoadItems 读取并反序列化 items.pb。
func LoadItems(path string) (*pb.ItemTable, error) {
	table := &pb.ItemTable{}
	if err := load(path, table); err != nil {
		return nil, fmt.Errorf("load items %s: %w", path, err)
	}
	return table, nil
}

// LoadTasks 读取并反序列化 tasks.pb。
func LoadTasks(path string) (*pb.TaskTable, error) {
	table := &pb.TaskTable{}
	if err := load(path, table); err != nil {
		return nil, fmt.Errorf("load tasks %s: %w", path, err)
	}
	return table, nil
}

// LoadActivities 读取并反序列化 activities.pb。
func LoadActivities(path string) (*pb.ActivityTable, error) {
	table := &pb.ActivityTable{}
	if err := load(path, table); err != nil {
		return nil, fmt.Errorf("load activities %s: %w", path, err)
	}
	return table, nil
}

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

// LoadPayments 读取并反序列化 payments.pb。
func LoadPayments(path string) (*pb.PaymentProductTable, error) {
	table := &pb.PaymentProductTable{}
	if err := load(path, table); err != nil {
		return nil, fmt.Errorf("load payments %s: %w", path, err)
	}
	return table, nil
}
