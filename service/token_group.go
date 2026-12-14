package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// ClearUnauthorizedTokenGroups resets every API key whose stored group lies
// outside its owner's usable groups. A key's group no longer affects routing
// or billing, but a stored value outside the owner's reach is removed so it
// can never be read as an authorization again. It is idempotent: a second run
// finds nothing left to clear.
func ClearUnauthorizedTokenGroups() error {
	tokens, err := model.ListTokensWithGroup()
	if err != nil {
		return err
	}
	ownerGroups := make(map[int]string, len(tokens))
	for _, token := range tokens {
		// "auto" never named a group of its own; it resolved to the owner's
		// selectable groups, so it stays as a label.
		if token.Group == "auto" {
			continue
		}
		ownerGroup, known := ownerGroups[token.UserId]
		if !known {
			ownerGroup, err = model.GetUserGroup(token.UserId, true)
			if err != nil {
				return err
			}
			ownerGroups[token.UserId] = ownerGroup
		}
		if GroupInUserUsableGroups(ownerGroup, token.Group) {
			continue
		}
		if err := token.ClearGroupSelection(); err != nil {
			return err
		}
		common.SysLog(common.LogText("cleared unauthorized token group %q for token %d", token.Group, token.Id))
	}
	return nil
}
