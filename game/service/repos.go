package service

import "github.com/zhenhuasu/mgame/game/repo"

type Repos struct {
	Users       repo.UserReader
	Roles       repo.RoleReader
	RoleCreator repo.RoleCreator
	RoleUpdater repo.RoleUpdater
	Tasks       repo.TaskStore
	Inventory   repo.InventoryStore
	Activities  repo.ActivityStore
	World       repo.WorldStore
	Guild       repo.GuildStore
}

func NewRepos(r repo.UserRepo) Repos {
	return Repos{
		Users:       r,
		Roles:       r,
		RoleCreator: r,
		RoleUpdater: r,
		Tasks:       r,
		Inventory:   r,
		Activities:  r,
		World:       r,
		Guild:       r,
	}
}
