package example

import (
	orm "github.com/samehelhawary/golara-framework/database/strata"
)

// Team has members. MembersCount is read-only: queries that count the
// members (WithCount) fill it; saves never write it.
//
// It appends its display name to its JSON.
//
//golara:model appends=display_name
type Team struct {
	orm.IDModel
	Name         string    `db:"name" fillable:""`
	MembersCount int64     `db:"members_count" readonly:""`
	Members      []*Member `rel:"hasMany"`
	// Roster is Members chaperoned: each member links back to the team.
	Roster []*Member `rel:"hasMany,chaperone"`
}

// DisplayName is the display_name append of Team.
func (t Team) DisplayName() string { return "Team " + t.Name }

// Member belongs to a team (touching it when saved), has one badge and
// many notes.
//
// Its timestamps are hidden from its JSON.
//
//golara:model hidden=created_at|updated_at
type Member struct {
	orm.IDModel
	TeamID int64   `db:"team_id"`
	Name   string  `db:"name" fillable:""`
	Team   *Team   `rel:"belongsTo,touch"`
	Badge  *Badge  `rel:"hasOne,foreignKey=owner_id,withDefault"`
	Notes  []*Note `rel:"hasMany"`
	// Drafts are notes made with the body "new", linked back to the
	// member.
	Drafts []*Note `rel:"hasMany,inverse=member,withAttributes=body:new,pendingAttributes"`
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
// Its JSON writes times as "2006-01-02 15:04".
//
//golara:model dateformat="2006-01-02 15:04"
type Note struct {
	orm.IDModel
	MemberID int64   `db:"member_id"`
	Body     string  `db:"body" fillable:""`
	Member   *Member `rel:"belongsTo,touch"`
}
