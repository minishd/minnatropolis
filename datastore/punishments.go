package datastore

import (
	"context"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/minishd/minnatropolis/datastore/scan2"
)

type PunishmentType string

const (
	PunishmentMute      PunishmentType = "mute"
	PunishmentBan       PunishmentType = "ban"
	PunishmentBanSilent PunishmentType = "ban_silent"
)

func (e *PunishmentType) Scan(src any) error {
	s := scanStringType[PunishmentType](src)
	switch s {
	case PunishmentMute, PunishmentBan, PunishmentBanSilent: // valid variants
		*e = s
		return nil
	default:
		panic("unknown punishment type from db")
	}
}

type Punishment struct {
	ID             uuid.UUID      `scan2:"0"`
	CreatedAt      time.Time      `scan2:"1"`
	PunishmentType PunishmentType `scan2:"2"`
	IsIPEnforced   bool           `scan2:"3"`
	ExpiresAt      *time.Time     `scan2:"4"`
	Reason         string         `scan2:"5"`
}

func (p *Punishment) IsHiddenToUser() bool {
	return p.PunishmentType == PunishmentBanSilent
}

func (p *Punishment) DoesBlockRegistration() bool {
	return p.PunishmentType == PunishmentBan
}

func (p *Punishment) DoesMakePlayerInvisible() bool {
	switch p.PunishmentType {
	case PunishmentBan, PunishmentBanSilent:
		return true
	case PunishmentMute:
		return false
	default:
		panic("unhandled punishment type")
	}
}

const sqlGetActivePunishmentForIP = `
SELECT p.id, p.created_at, p.punishment_type, p.is_ip_enforced, p.expires_at, p.reason FROM punishments p
JOIN punishment_ips pi ON pi.punishment = p.id
WHERE pi.ip = $1
  AND pi.ended_at IS NULL
  AND (p.expires_at IS NULL OR CURRENT_TIMESTAMP < p.expires_at)`

func (ds *DataStore) GetActivePunishmentForIP(ip netip.Addr) (*Punishment, error) {
	ctx := context.Background()
	return scan2.ScanOne2[Punishment](ctx, ds.pool, sqlGetActivePunishmentForIP, ip)
}

type PunishmentIP struct {
	ID         uuid.UUID  `scan2:"0"`
	CreatedAt  time.Time  `scan2:"1"`
	IP         netip.Addr `scan2:"2"`
	Punishment uuid.UUID  `scan2:"3"`
	EndedAt    *time.Time `scan2:"4"`
}

const sqlSetIPPunishmentGetActiveRelation = `
SELECT pi.*
FROM punishment_ips pi
JOIN punishments p ON p.id = pi.punishment
WHERE pi.ip = $1
  AND p.expires_at > CURRENT_TIMESTAMP`

const sqlSetIPPunishmentEndRelation = `
UPDATE punishment_ips
SET ended_at = CURRENT_TIMESTAMP
WHERE id = $1`

const sqlSetIPPunishmentMakeRelation = `
INSERT INTO punishment_ips (ip, punishment)
VALUES ($1, $2)`

func (ds *DataStoreTx) SetIPPunishment(ip netip.Addr, punishID uuid.UUID) error {
	ctx := context.Background()

	// Make sure the IP doesn't already have an active punishment
	rel, err := scan2.ScanOne2[PunishmentIP](ctx, ds.pool, sqlSetIPPunishmentGetActiveRelation, ip)
	if err != nil {
		return err
	}

	// If there is an active punishment, we need to
	// end it before we apply the new one
	if rel != nil {
		if err := mustOneHit(ds.pool.Exec(ctx, sqlSetIPPunishmentEndRelation, rel.ID)); err != nil {
			return err
		}
	}

	// Next, create the relation between the punishment and the IP
	if _, err := ds.pool.Exec(ctx, sqlSetIPPunishmentMakeRelation, rel.IP, punishID); err != nil {
		return err
	}

	return nil
}

type PunishmentUser struct {
	ID          uuid.UUID  `scan2:"0"`
	CreatedAt   time.Time  `scan2:"1"`
	RelatedUser uuid.UUID  `scan2:"2"`
	Punishment  uuid.UUID  `scan2:"3"`
	EndedAt     *time.Time `scan2:"4"`
}

const sqlSetUserPunishmentGetActiveRelation = `
SELECT pu.*
FROM punishment_users pu
JOIN punishments p ON p.id = pu.punishment
WHERE pu.related_user = $1
  AND p.expires_at > CURRENT_TIMESTAMP`

const sqlSetUserPunishmentEndRelation = `
UPDATE punishment_users
SET ended_at = CURRENT_TIMESTAMP
WHERE id = $1`

const sqlSetUserPunishmentMakeRelation = `
INSERT INTO punishment_users (related_user, punishment)
VALUES ($1, $2)`

func (ds *DataStoreTx) SetUserPunishment(userID, punishID uuid.UUID) error {
	ctx := context.Background()

	// Make sure they don't have a relation to a punishment that
	// has already expired.
	rel, err := scan2.ScanOne2[PunishmentUser](ctx, ds.pool, sqlSetUserPunishmentGetActiveRelation, userID)
	if err != nil {
		return err
	}

	// If there is a non-ended relation, we need to end it first
	// (users can only have one active punishment)
	if rel != nil {
		if err := mustOneHit(ds.pool.Exec(ctx, sqlSetUserPunishmentEndRelation, rel.ID)); err != nil {
			return err
		}
	}

	// Next, create the relation
	// between the punishment and the user
	if _, err := ds.pool.Exec(ctx, sqlSetUserPunishmentMakeRelation, userID, punishID); err != nil {
		return err
	}

	return nil
}

const sqlCreatePunishment = `
INSERT INTO punishments (punishment_type, is_ip_enforced, expires_at, reason)
VALUES ($1, $2, $3, $4)
RETURNING *`

func (ds *DataStore) CreatePunishment(ptype PunishmentType, ipEnforced bool, expiresAt *time.Time, reason string) (*Punishment, error) {
	ctx := context.Background()
	return scan2.ScanOne2[Punishment](ctx, ds.pool, sqlCreatePunishment, ptype, ipEnforced, expiresAt, reason)
}

const sqlEndUserRelationsForPunishment = `
UPDATE punishment_users
SET ended_at = CURRENT_TIMESTAMP
WHERE punishment = $1`

func (ds *DataStore) EndUserRelationsForPunishment(punishID uuid.UUID) error {
	ctx := context.Background()

	// Update rows..
	// No updates is an error
	return mustSomeHit(ds.pool.Exec(ctx, sqlEndUserRelationsForPunishment, punishID))
}

const sqlEndIPRelationsForPunishment = `
UPDATE punishment_ips
SET ended_at = CURRENT_TIMESTAMP
WHERE punishment = $1`

func (ds *DataStore) EndIPRelationsForPunishment(punishID uuid.UUID) error {
	ctx := context.Background()

	// Update rows..
	// No updates is an error also
	return mustSomeHit(ds.pool.Exec(ctx, sqlEndIPRelationsForPunishment, punishID))
}

const sqlAdjustPunishment = `
UPDATE punishments
SET reason     = $2
    expires_at = $3
WHERE id = $1`

func (ds *DataStore) AdjustPunishment(punishID uuid.UUID, reason string, expiresAt *time.Time) error {
	ctx := context.Background()

	// Apply..
	return mustOneHit(ds.pool.Exec(ctx, sqlAdjustPunishment, punishID, reason, expiresAt))
}
