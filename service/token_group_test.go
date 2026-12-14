package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupTokenGroupSweepTest(t *testing.T) {
	t.Helper()

	originalDB, originalLogDB := model.DB, model.LOG_DB
	originalMaster, originalCache, originalRedis := common.IsMasterNode, common.MemoryCacheEnabled, common.RedisEnabled
	originalUsableGroups := setting.UserUsableGroups2JSONString()
	originalRatios := ratio_setting.GroupRatio2JSONString()
	originalSpecial := ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup.ReadAll()

	t.Setenv("SQL_DSN", os.Getenv("TEST_CHANNEL_SQL_DSN"))
	t.Setenv("LOG_SQL_DSN", "")
	common.IsMasterNode, common.MemoryCacheEnabled, common.RedisEnabled = false, false, false
	common.SQLitePath = filepath.Join(t.TempDir(), "token-group.db")
	require.NoError(t, model.InitDB())
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.Token{}))

	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","vip":"VIP","svip":"SVIP"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"vip":1,"svip":1}`))
	// svip stays listed for everyone but is taken away from vip.
	special := ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup
	special.Clear()
	special.Set("vip", map[string]string{"-:svip": ""})

	t.Cleanup(func() {
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(originalUsableGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalRatios))
		special.Clear()
		special.AddAll(originalSpecial)
		// Release the file before the temporary directory is removed.
		if sqlDB, err := model.DB.DB(); err == nil {
			require.NoError(t, sqlDB.Close())
		}
		common.IsMasterNode, common.MemoryCacheEnabled, common.RedisEnabled = originalMaster, originalCache, originalRedis
		model.DB, model.LOG_DB = originalDB, originalLogDB
		common.SQLitePath = ""
	})
}

// A stored group outside its owner's reach is dropped together with the Auto
// companions that only existed to serve it; a reachable group is left alone.
func TestClearUnauthorizedTokenGroups(t *testing.T) {
	setupTokenGroupSweepTest(t)

	vipOwner := model.User{Username: "sweep-vip", Password: "placeholder", Group: "vip", Status: common.UserStatusEnabled, AffCode: "sweep-vip-aff"}
	defaultOwner := model.User{Username: "sweep-default", Password: "placeholder", Group: "default", Status: common.UserStatusEnabled, AffCode: "sweep-default-aff"}
	require.NoError(t, model.DB.Create(&vipOwner).Error)
	require.NoError(t, model.DB.Create(&defaultOwner).Error)

	cases := []struct {
		name           string
		token          model.Token
		wantGroup      string
		wantAutoGroups string
		wantCrossGroup bool
	}{
		{
			name:           "group outside the owner's reach",
			token:          model.Token{UserId: vipOwner.Id, Key: "sweepkeyunauthorized0123456789abcdefghij", Name: "unauthorized", Status: common.TokenStatusEnabled, Group: "svip", CrossGroupRetry: true, AutoGroups: `["svip"]`},
			wantGroup:      "",
			wantAutoGroups: "",
		},
		{
			name:      "group inside the owner's reach",
			token:     model.Token{UserId: vipOwner.Id, Key: "sweepkeyreachable0123456789abcdefghijkl", Name: "reachable", Status: common.TokenStatusEnabled, Group: "default"},
			wantGroup: "default",
		},
		{
			name:           "auto label",
			token:          model.Token{UserId: vipOwner.Id, Key: "sweepkeyautolabel0123456789abcdefghijkl", Name: "auto", Status: common.TokenStatusEnabled, Group: "auto", AutoGroups: `["vip"]`},
			wantGroup:      "auto",
			wantAutoGroups: `["vip"]`,
		},
		{
			name:      "group outside a different owner's reach",
			token:     model.Token{UserId: defaultOwner.Id, Key: "sweepkeyotherowner0123456789abcdefghi", Name: "other owner", Status: common.TokenStatusEnabled, Group: "svip"},
			wantGroup: "svip",
		},
	}
	for index := range cases {
		require.NoError(t, model.DB.Create(&cases[index].token).Error)
	}

	require.NoError(t, ClearUnauthorizedTokenGroups())
	// A second run must find nothing left to clear.
	require.NoError(t, ClearUnauthorizedTokenGroups())

	for _, tc := range cases {
		var stored model.Token
		require.NoError(t, model.DB.Take(&stored, tc.token.Id).Error)
		assert.Equal(t, tc.wantGroup, stored.Group, tc.name)
		assert.Equal(t, tc.wantAutoGroups, stored.AutoGroups, tc.name)
		assert.Equal(t, tc.wantCrossGroup, stored.CrossGroupRetry, tc.name)
	}
}
