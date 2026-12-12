import unittest

from schema import (
    TableMeta,
    compile_schema,
    generate_go_dataconfig,
    generate_go_loaders,
    generate_go_schema,
    generate_go_validators,
    generate_proto_files,
)


class SchemaTest(unittest.TestCase):
    def build_schema(self):
        common = [
            ("Reward", '{"type":{REWARD_ITEM,REWARD_CURRENCY}@ops(REWARD_ITEM=item,REWARD_CURRENCY=currency),"id":int64!@min(0),"count":int64!@min(1)}'),
            ("Schedule", '{"type":{fixed,cycle}@string}@file(activities.proto)'),
        ]
        demo_meta = TableMeta(
            table="mgame.data.DemoTable",
            output="demo.pb",
            repeated="demos",
        )
        demo_headers = ["id", "name", "status", "extra", "rewards"]
        demo_cells = [
            "string!@unique",
            "string!",
            "{new,old}@string@ops(new=new,old=old)",
            "string@default(hello)",
            "[Reward]!@ref(items.id,when=type:REWARD_ITEM)",
        ]
        activity_meta = TableMeta(
            table="mgame.data.ActivityTable",
            output="activities.pb",
            repeated="activities",
        )
        activity_headers = ["id", "schedule", "rewards"]
        activity_cells = ["string!@unique", "Schedule!", "[Reward]!"]
        return compile_schema(
            "mgame.data",
            common,
            [
                (demo_meta, demo_headers, demo_cells),
                (activity_meta, activity_headers, activity_cells),
            ],
        )

    def test_new_field_requires_only_excel_schema(self):
        schema = self.build_schema()
        files = generate_proto_files(schema)
        self.assertIn("message Demo {", files["demo.proto"])
        self.assertIn("string extra = 4;", files["demo.proto"])
        self.assertIn("repeated Reward rewards = 5;", files["demo.proto"])
        self.assertIn('import "common.proto";', files["demo.proto"])
        self.assertEqual(
            schema.to_dict()["messages"]["Demo"]["fields"][2]["rules"][0]["args"],
            "",
        )

    def test_schedule_owner_controls_generated_proto(self):
        files = generate_proto_files(schema=self.build_schema())
        self.assertNotIn("message Schedule", files["common.proto"])
        self.assertIn("message Schedule", files["activities.proto"])
        self.assertIn("message Activity {", files["activities.proto"])
        self.assertIn('import "common.proto";', files["activities.proto"])

    def test_enum_generates_typed_constants_and_helpers(self):
        generated = generate_go_schema(self.build_schema())
        self.assertIn("type RewardType int32", generated)
        self.assertIn("RewardTypeItem RewardType = 1", generated)
        self.assertIn("func RewardTypeFrom(v int32) (RewardType, bool)", generated)
        self.assertIn("type DemoStatus string", generated)
        self.assertIn('DemoStatusNew DemoStatus = "new"', generated)
        self.assertNotIn("DemoStatusOp", generated)

    def test_meta_api_overrides_generated_names(self):
        meta = TableMeta(
            table="mgame.data.CustomTable",
            output="custom.pb",
            repeated="customs",
            api="CustomRow",
        )
        schema = compile_schema("mgame.data", [], [(meta, ["id"], ["string!"])])
        self.assertIn("func LoadCustomRow(path string)", generate_go_loaders(schema))
        self.assertIn("func ValidateCustomRow(", generate_go_validators(schema))

    def test_dataconfig_generates_load_all(self):
        generated = generate_go_dataconfig(self.build_schema())
        self.assertIn("type DataConfig struct", generated)
        self.assertIn("func LoadAll(dir string) (*DataConfig, error)", generated)
        self.assertIn("newReadOnlyTable", generated)

    def test_loaders_and_validators_follow_output_stem(self):
        schema = self.build_schema()
        loaders = generate_go_loaders(schema)
        validators = generate_go_validators(schema)
        self.assertIn("func LoadDemo(path string) (*pb.DemoTable, error)", loaders)
        self.assertIn("func LoadActivities(path string)", loaders)
        self.assertIn("ValidateDemo", validators)
        self.assertIn("ValidateActivities", validators)


if __name__ == "__main__":
    unittest.main()
