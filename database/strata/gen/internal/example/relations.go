package example

import (
	orm "github.com/samehelhawary/golara-framework/database/strata"
)

// Team has members. MembersCount is read-only: queries that count the
// members (WithCount) fill it; saves never write it.
//
//golara:model
type Team struct {
	orm.IDModel
	Name         string   `db:"name" fillable:""`
	MembersCount int64    `db:"members_count" readonly:""`
	Members      []Member `rel:"hasMany"`
}

// Member belongs to a team (touching it when saved), has one badge and
// many notes.
//
//golara:model
type Member struct {
	orm.IDModel
	TeamID int64  `db:"team_id"`
	Name   string `db:"name" fillable:""`
	Team   *Team  `rel:"belongsTo,touch"`
	Badge  *Badge `rel:"hasOne,foreignKey=owner_id,withDefault"`
	Notes  []Note `rel:"hasMany"`
}

// Badge belongs to a member through a custom foreign key.
//
//golara:model
type Badge struct {
	orm.IDModel
	OwnerID int64   `db:"owner_id"`
	Label   string  `db:"label" fillable:""`
	Owner   *Member `rel:"belongsTo,foreignKey=owner_id"`
}

// Note belongs to a member and touches it.
//
//golara:model
type Note struct {
	orm.IDModel
	MemberID int64   `db:"member_id"`
	Body     string  `db:"body" fillable:""`
	Member   *Member `rel:"belongsTo,touch"`
}
