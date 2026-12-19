package repo

import (
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/zhenhuasu/mgame/guild/model"
)

func testTime(min int) time.Time {
	return time.Date(2026, 1, 1, 0, min, 0, 0, time.UTC)
}

func TestPlanLegacyMigrationMergesAndRepairs(t *testing.T) {
	existing := []guildDoc{
		{
			GuildID: 1, Name: "g1", LeaderRoleID: 101, MemberCount: 1,
			Members: []memberDoc{
				{RoleID: 101, RoleName: "embedded-leader", Position: model.PositionLeader},
			},
		},
		{
			GuildID: 2, Name: "g2", LeaderRoleID: 200, MemberCount: 1,
			Members: []memberDoc{
				{RoleID: 201, RoleName: "existing-member", Position: model.PositionMember},
			},
		},
		{
			GuildID: 3, Name: "g3", LeaderRoleID: 301, MemberCount: 1,
			Members: []memberDoc{
				{RoleID: 301, RoleName: "leader-pos-missing", Position: model.PositionMember},
			},
		},
	}
	legacy := []legacyMemberDoc{
		// 已在内嵌成员中：应跳过，不重复追加，并保留已有字段
		{GuildID: 1, RoleID: 101, RoleName: "legacy-leader", Position: model.PositionLeader},
		{GuildID: 1, RoleID: 102, RoleName: "legacy-member", Position: model.PositionMember},
		{GuildID: 2, RoleID: 200, RoleName: "legacy-leader", Position: model.PositionLeader},
		{GuildID: 3, RoleID: 302, RoleName: "legacy-member", Position: model.PositionMember},
	}

	affected, err := planLegacyMigration(existing, legacy)
	if err != nil {
		t.Fatalf("planLegacyMigration: %v", err)
	}
	if len(affected) != 3 {
		t.Fatalf("affected guilds=%d want 3", len(affected))
	}
	byID := make(map[int64]guildDoc, len(affected))
	for _, g := range affected {
		byID[g.GuildID] = g
	}

	g1 := byID[1]
	if g1.MemberCount != 2 || len(g1.Members) != 2 {
		t.Fatalf("g1 count=%d members=%d want 2", g1.MemberCount, len(g1.Members))
	}
	if g1.Members[0].RoleName != "embedded-leader" {
		t.Fatalf("g1 duplicate role should preserve embedded name, got %q", g1.Members[0].RoleName)
	}
	if g1.LeaderRoleID != 101 {
		t.Fatalf("g1 leader=%d want 101", g1.LeaderRoleID)
	}

	g2 := byID[2]
	if g2.MemberCount != 2 || g2.LeaderRoleID != 200 {
		t.Fatalf("g2 count=%d leader=%d want 2/200", g2.MemberCount, g2.LeaderRoleID)
	}
	leaderPositions := 0
	for _, m := range g2.Members {
		if m.RoleID == 200 && m.Position == model.PositionLeader {
			leaderPositions++
		}
	}
	if leaderPositions != 1 {
		t.Fatalf("g2 leader position count=%d want 1", leaderPositions)
	}

	g3 := byID[3]
	if g3.MemberCount != 2 || g3.LeaderRoleID != 301 {
		t.Fatalf("g3 count=%d leader=%d want 2/301", g3.MemberCount, g3.LeaderRoleID)
	}
	if g3.Members[0].Position != model.PositionLeader {
		t.Fatalf("g3 leader position not repaired: %+v", g3.Members[0])
	}

	// 验证通过
	check := []guildDoc{g1, g2, g3}
	if err := verifyLegacyMigration(check, legacy, map[int64]bool{1: true, 2: true, 3: true}); err != nil {
		t.Fatalf("verifyLegacyMigration: %v", err)
	}
}

func TestPlanLegacyMigrationRejectsInvalidData(t *testing.T) {
	base := guildDoc{
		GuildID: 1, Name: "g1", LeaderRoleID: 10, MemberCount: 1,
		Members: []memberDoc{{RoleID: 10, Position: model.PositionLeader}},
	}
	cases := []struct {
		name     string
		existing []guildDoc
		legacy   []legacyMemberDoc
		wantErr  string
	}{
		{
			name:     "missing guild",
			existing: []guildDoc{base},
			legacy:   []legacyMemberDoc{{GuildID: 99, RoleID: 20}},
			wantErr:  "references missing guild",
		},
		{
			name:     "duplicate legacy role",
			existing: []guildDoc{base, {GuildID: 2, LeaderRoleID: 21, Members: []memberDoc{{RoleID: 21, Position: model.PositionLeader}}}},
			legacy:   []legacyMemberDoc{{GuildID: 1, RoleID: 30}, {GuildID: 2, RoleID: 30}},
			wantErr:  "appears more than once",
		},
		{
			name: "cross guild owner conflict",
			existing: []guildDoc{
				base,
				{GuildID: 2, LeaderRoleID: 21, Members: []memberDoc{{RoleID: 21, Position: model.PositionLeader}}},
			},
			legacy:  []legacyMemberDoc{{GuildID: 2, RoleID: 10}},
			wantErr: "owner conflict",
		},
		{
			name: "multiple leaders",
			existing: []guildDoc{{
				GuildID: 1, LeaderRoleID: 10, Members: []memberDoc{
					{RoleID: 10, Position: model.PositionLeader},
					{RoleID: 11, Position: model.PositionLeader},
				},
			}},
			legacy:  []legacyMemberDoc{{GuildID: 1, RoleID: 12}},
			wantErr: "multiple leader",
		},
		{
			name: "leader not member",
			existing: []guildDoc{{
				GuildID: 1, LeaderRoleID: 10, Members: []memberDoc{
					{RoleID: 11, Position: model.PositionMember},
				},
			}},
			legacy:  []legacyMemberDoc{{GuildID: 1, RoleID: 12}},
			wantErr: "has no member",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := planLegacyMigration(tc.existing, tc.legacy)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err=%v want contains %q", err, tc.wantErr)
			}
		})
	}
}

func TestVerifyLegacyMigrationDetectsDrift(t *testing.T) {
	legacy := []legacyMemberDoc{{GuildID: 1, RoleID: 11}}
	all := []guildDoc{{
		GuildID: 1, LeaderRoleID: 10, MemberCount: 3,
		Members: []memberDoc{
			{RoleID: 10, Position: model.PositionLeader},
			{RoleID: 11, Position: model.PositionMember},
		},
	}}
	err := verifyLegacyMigration(all, legacy, map[int64]bool{1: true})
	if err == nil || !strings.Contains(err.Error(), "member_count") {
		t.Fatalf("err=%v want member_count mismatch", err)
	}
}

func TestDuplicateKeyFields(t *testing.T) {
	flat, err := bson.Marshal(bson.M{"members.role_id": int64(11)})
	if err != nil {
		t.Fatal(err)
	}
	if fields := duplicateKeyFields(flat); !fields["members.role_id"] {
		t.Fatalf("flat unsupported: %v", fields)
	}
	nested, err := bson.Marshal(bson.M{"members": bson.M{"role_id": int64(11)}})
	if err != nil {
		t.Fatal(err)
	}
	if fields := duplicateKeyFields(nested); !fields["members.role_id"] {
		t.Fatalf("nested unsupported: %v", fields)
	}
	name, err := bson.Marshal(bson.M{"name": "g1"})
	if err != nil {
		t.Fatal(err)
	}
	if fields := duplicateKeyFields(name); !fields["name"] {
		t.Fatalf("name unsupported: %v", fields)
	}
}
