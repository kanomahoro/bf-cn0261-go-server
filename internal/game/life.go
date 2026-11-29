package game

import (
	"fmt"
	"sync"
	"time"

	"github.com/kanomahoro/bf-cn0261-go-server/internal/protocol"
)

// rescueWindow bounds the server-side correlation between a rescue request and
// its confirmation. It is a server policy value, not a protocol constant.
const rescueWindow = 5 * time.Second

type lifeState int

const (
	stateActive lifeState = iota
	stateStunned
	stateStunRecovering
	stateBubbled
	stateKicked
	stateDying
	stateDead
	stateRespawnWaiting
	stateRespawnOffered
	stateRespawnConfirmed
)

type lifePlayer struct {
	objectID uint32
	team     uint8
	state    lifeState

	bubbleSettled bool
	knockTick     *uint32

	rescueRequests [maxRoomSlots]*time.Time
	kickRequests   [maxRoomSlots]*time.Time
	kickTarget     *uint32
	kickStyle      uint32
	clearKick      bool

	completedRescuer *uint32
	completionUntil  time.Time

	deadReported bool
	respawnAsked *time.Time
	spawnIndex   uint32
	score        protocol.BattleScore
	// gone marks a seat whose player left the round: its object stops answering
	// life events, so a departed character cannot still be hit or scored.
	gone bool
}

// BattleLife tracks victim-reported knockdown, resuce and kick events for one
// match. The original server never authored health; it correlated the events
// the clients report and tallied the score.
type BattleLife struct {
	// mu guards every player field: life events arrive on the reporting
	// player's goroutine while scores and respawns are read elsewhere.
	mu      sync.RWMutex
	players [maxRoomSlots]lifePlayer
	now     func() time.Time
	// teamless marks the individual hot-blood battle: every seat is its own
	// side, so the team comparisons below must not treat a shared zero team as
	// friendly, and no seat can rescue another.
	teamless bool
	// npcRounds marks a round whose victims and attackers are not only seats: the
	// pirate battle runs its mobs on the host's client, so a bubble on a mob and a
	// mob knocking a seat are reported with object ids this tracker never bound.
	// Those reports score for the character they name, or change the seat's state
	// when the attacker is a mob (2026-11-14: bubbles, pops and rescues counted 0).
	npcRounds bool
	// npcFeed marks a round whose client-hosted NPCs or devices can bubble a
	// seat without being score members: the sniper battle's AI map and the item
	// battle's deployed turret. The seat still has to enter the bubble state so a
	// later player pop scores, while NPC/device victims and attackers are
	// forwarded without any bubble/pang credit. It is deliberately separate from
	// npcRounds, which scores the pirate and raid mobs.
	npcFeed bool
	// selfDamage marks the ordinary two-team rounds that keep the bubble-and-
	// rescue stage. There a grenade or item effect can stun or bubble the seat
	// that caused it, and the client reports that as a knock whose actor is the
	// victim. The seat must enter the state so a later opponent pop scores; the
	// thrower is never credited. The hot-blood, zombie, pirate and raid rounds
	// keep refusing a self-reported knock exactly as before.
	selfDamage bool
	// specialKickScores marks the round whose client reports a bubble popped by a
	// weapon as a special kick: the sniper battle, the one mode where that report
	// was seen (2026-11-11). Any other round keeps refusing it, so a mode that
	// never sends it cannot have its scoring changed by this path.
	specialKickScores bool
}

// NewBattleLife builds the tracker.
func NewBattleLife(now func() time.Time, teamless bool) *BattleLife {
	if now == nil {
		now = time.Now
	}
	return &BattleLife{now: now, teamless: teamless}
}

// Bind associates a slot with its round object id and frozen team.
func (l *BattleLife) Bind(slot uint8, objectID uint32, team uint8) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if slot >= maxRoomSlots || objectID < 1000000 || (objectID-1000000)/100000 != uint32(slot) ||
		team > 2 || (team < 1 && !(l.teamless && team == 0)) {
		return fmt.Errorf("battle life requires a player object and frozen team")
	}
	player := &l.players[slot]
	if player.objectID != 0 && (player.objectID != objectID || player.team != team) {
		return fmt.Errorf("character initialization changed object or team within the round")
	}
	player.objectID = objectID
	player.team = team
	return nil
}

// validMarker reports whether a spawn marker sits in a seat's own group. A
// teamless seat may use either battle group: in the individual hot-blood battle
// the markers are just points on the map, not a side.
func (l *BattleLife) validMarker(team uint8, spawnIndex uint32) bool {
	if within := spawnIndex % 10; within < 1 || within > 8 {
		return false
	}
	group := spawnIndex / 10
	if l.teamless {
		return group == 1 || group == 2
	}
	return group == uint32(team)
}

// AdoptSpawnIndex lets the client's own marker win, as long as it still belongs
// to the team block. Anything outside the block is a protocol error.
func (l *BattleLife) AdoptSpawnIndex(slot uint8, spawnIndex uint32) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if slot >= maxRoomSlots || l.players[slot].objectID == 0 {
		return fmt.Errorf("spawn adoption requires an initialized player")
	}
	player := &l.players[slot]
	// A teamless round leaves the spawn point to the client: the individual mode
	// picks it locally the way the zombie battle does, so the marker it reports is
	// taken as it is. In a seated round the marker names a side, which is why the
	// group check stays there.
	if !l.teamless && !l.validMarker(player.team, spawnIndex) {
		return fmt.Errorf("respawn confirmation changed the selected spawn")
	}
	player.spawnIndex = spawnIndex
	return nil
}

// SpawnIndex returns the marker the server last offered to one slot.
func (l *BattleLife) SpawnIndex(slot uint8) uint32 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if slot >= maxRoomSlots {
		return 0
	}
	return l.players[slot].spawnIndex
}

// Reset clears the whole tracker for a new round.
func (l *BattleLife) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.players = [maxRoomSlots]lifePlayer{}
}

func (l *BattleLife) find(objectID uint32) (uint8, error) {
	if objectID < 1000000 || (objectID-1000000)/100000 >= maxRoomSlots {
		return 0, fmt.Errorf("life event has an invalid player object")
	}
	slot := uint8((objectID - 1000000) / 100000)
	if l.players[slot].objectID != objectID || l.players[slot].gone {
		return 0, fmt.Errorf("life event object was not initialized by this round")
	}
	return slot, nil
}

// Drop takes a seat out of the round. Every later event that names its object is
// refused, so the seat that a departing player left behind cannot be hit, scored
// or rescued while the round keeps running.
func (l *BattleLife) Drop(slot uint8) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if int(slot) >= maxRoomSlots {
		return
	}
	l.players[slot].gone = true
}

// CanFire reports whether the player may attack.
func (l *BattleLife) CanFire(slot uint8) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if slot >= maxRoomSlots || l.players[slot].objectID == 0 {
		return false
	}
	return l.players[slot].state == stateActive
}

// ReturnToNormal leaves stun recovery.
func (l *BattleLife) ReturnToNormal(slot uint8) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if slot >= maxRoomSlots || l.players[slot].objectID == 0 {
		return false
	}
	if l.players[slot].state == stateStunRecovering {
		l.players[slot].state = stateActive
	}
	return l.players[slot].state == stateActive
}

// AreOpponents reports the frozen team relation.
func (l *BattleLife) AreOpponents(sourceSlot uint8, targetObject uint32) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if sourceSlot >= maxRoomSlots || l.players[sourceSlot].objectID == 0 {
		return false, fmt.Errorf("damage source requires an initialized member")
	}
	target, err := l.find(targetObject)
	if err != nil {
		return false, err
	}
	return l.players[sourceSlot].team != l.players[target].team, nil
}

// Score returns a slot's tally.
func (l *BattleLife) Score(slot uint8) (protocol.BattleScore, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if slot >= maxRoomSlots || l.players[slot].objectID == 0 {
		return protocol.BattleScore{}, fmt.Errorf("player score requires an initialized member")
	}
	return l.players[slot].score, nil
}

// Team returns the frozen team of a slot.
func (l *BattleLife) Team(slot uint8) uint8 { return l.players[slot].team }

// ObjectID returns the slot's object id.
func (l *BattleLife) ObjectID(slot uint8) uint32 { return l.players[slot].objectID }

func increment(value *uint16) {
	if *value < 0xFFFF {
		*value++
	}
}

func (l *BattleLife) validateReporter(slot uint8, objectID uint32) error {
	found, err := l.find(objectID)
	if err != nil {
		return err
	}
	if found != slot {
		return fmt.Errorf("peer event does not identify the bound character")
	}
	return nil
}

func (l *BattleLife) clearTransient(player *lifePlayer) {
	player.rescueRequests = [maxRoomSlots]*time.Time{}
	player.kickRequests = [maxRoomSlots]*time.Time{}
	player.kickTarget = nil
	player.completedRescuer = nil
}

// ConvertTeam moves one seat to another team without touching its life state.
// The zombie battle needs it: a converted seat keeps taking part immediately,
// because its own client revives it on the repeated team notice.
func (l *BattleLife) ConvertTeam(slot uint8, team uint8) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if slot >= maxRoomSlots || l.players[slot].objectID == 0 {
		return false
	}
	player := &l.players[slot]
	player.team = team
	// The client revives the seat itself, so the tracker is told the same: a seat
	// left in the dead state would have its shots refused and its next death
	// report dropped.
	player.state = stateActive
	player.deadReported = false
	player.respawnAsked = nil
	l.clearTransient(player)
	return true
}

// BoundObject reports whether an object id is one of this round's player
// objects. A cooperative round's mobs share the combat stream with the seats, and
// their ids must never be mistaken for a seat's.
func (l *BattleLife) BoundObject(object uint32) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err := l.find(object)
	return err == nil
}

// Apply processes one life event reported by sourceSlot.
func (l *BattleLife) Apply(sourceSlot uint8, event protocol.PeerLifeEvent) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	victimSlot, err := l.find(event.VictimObject)
	if err != nil {
		if l.npcRounds {
			return l.applyNpcVictim(event)
		}
		if l.npcFeed {
			// A client-hosted NPC is not a seat: the event is forwarded by the
			// caller, but nothing here can score or change a player state.
			return false, nil
		}
		return false, err
	}

	switch event.Kind {
	case protocol.LifeEndStunned:
		if err := l.validateReporter(sourceSlot, event.VictimObject); err != nil {
			return false, err
		}
		victim := &l.players[victimSlot]
		if victim.state != stateStunned {
			return false, nil
		}
		victim.state = stateStunRecovering
		return true, nil

	case protocol.LifeBubbleSettled, protocol.LifeSelfPopOut:
		if err := l.validateReporter(sourceSlot, event.VictimObject); err != nil {
			return false, err
		}
		victim := &l.players[victimSlot]
		if victim.state != stateBubbled {
			// The sniper AI map's NPC bubble only reports gppLockInto (32801):
			// the NPC has no seat that could send 32787, so the lock-in is the
			// transition itself. Ordinary rounds keep requiring an earlier bubble.
			if event.Kind != protocol.LifeBubbleSettled || !l.npcFeed || !hittable(victim.state) {
				return false, nil
			}
			victim.state = stateBubbled
			victim.bubbleSettled = false
			victim.deadReported = false
			l.clearTransient(victim)
		}
		if event.Kind == protocol.LifeBubbleSettled {
			if victim.bubbleSettled {
				return false, nil
			}
			victim.bubbleSettled = true
			return true, nil
		}
		if !victim.bubbleSettled || event.ActorObject != protocol.Unset {
			return false, nil
		}
		victim.state = stateActive
		victim.bubbleSettled = false
		victim.respawnAsked = nil
		l.clearTransient(victim)
		return true, nil

	case protocol.LifeDying, protocol.LifeDead:
		if err := l.validateReporter(sourceSlot, event.VictimObject); err != nil {
			return false, err
		}
		victim := &l.players[victimSlot]
		if event.Kind == protocol.LifeDying {
			// A direct death arrives without a bubble, and the seat it happens to may
			// still be stunned from the effect that set it up.
			if victim.state != stateBubbled && !hittable(victim.state) {
				return false, nil
			}
			victim.state = stateDying
		} else {
			if victim.deadReported || victim.state == stateDead ||
				victim.state == stateRespawnOffered || victim.state == stateRespawnConfirmed {
				return false, nil
			}
			victim.deadReported = true
			if victim.state != stateRespawnWaiting {
				victim.state = stateDead
			}
		}
		l.clearTransient(victim)
		return true, nil
	}

	actorSlot, err := l.find(event.ActorObject)
	if err != nil {
		if l.npcRounds {
			return l.applyNpcActor(sourceSlot, victimSlot, event)
		}
		if l.npcFeed {
			return l.applyNpcFeed(sourceSlot, victimSlot, event)
		}
		return false, err
	}
	reporter := victimSlot
	if event.Kind == protocol.LifeTryRescue {
		reporter = actorSlot
	}
	// A self-inflicted stun or knock is a real client report in the ordinary
	// two-team rounds: the actor and the victim are the same seat. It only moves
	// that seat's state; no counter may be credited to the thrower.
	selfHit := l.selfDamage &&
		(event.Kind == protocol.LifeKnocked || event.Kind == protocol.LifeStunned) &&
		victimSlot == actorSlot
	if sourceSlot != reporter || (victimSlot == actorSlot && !selfHit) {
		return false, fmt.Errorf("life event was not sent by its authenticated reporter")
	}

	victim := &l.players[victimSlot]
	actor := &l.players[actorSlot]

	switch event.Kind {
	case protocol.LifeStunned:
		if (!selfHit && !l.opposes(victim.team, actor.team)) || victim.state != stateActive {
			return false, nil
		}
		victim.state = stateStunned
		victim.kickTarget = nil
		return true, nil

	case protocol.LifeKnocked:
		tick := event.Tick & 0xFFFFFF
		elapsed := uint32(1)
		if victim.knockTick != nil {
			elapsed = (tick - *victim.knockTick) & 0xFFFFFF
		}
		opponents := l.opposes(victim.team, actor.team)
		if (!selfHit && !opponents) || !hittable(victim.state) ||
			elapsed == 0 || elapsed >= 0x800000 {
			return false, nil
		}
		tickCopy := tick
		victim.knockTick = &tickCopy
		victim.deadReported = false
		if event.DirectDeath {
			victim.state = stateDying
		} else {
			victim.state = stateBubbled
		}
		victim.bubbleSettled = false
		l.clearTransient(victim)
		// A direct death is the hit that took the victim's last life: the client
		// reports it as a knockdown whose victim never enters a bubble, so no
		// kick ever follows and the kill would otherwise go uncounted. Credit the
		// attacker with the pang, which is also what puts the +1 on their team,
		// because a team's score is the sum of its members' pang counts.
		if event.DirectDeath {
			if l.opposes(victim.team, actor.team) && !selfHit {
				increment(&actor.score.PangCount)
			}
			return true, nil
		}
		if !selfHit && l.opposes(victim.team, actor.team) {
			increment(&actor.score.BubbleCount)
		}
		return true, nil
	}

	if l.teamless || victim.team != actor.team {
		return false, fmt.Errorf("rescue requires members of the same frozen team")
	}

	now := l.now()
	switch event.Kind {
	case protocol.LifeTryRescue:
		if victim.state != stateBubbled || actor.state != stateActive {
			return false, nil
		}
		deadline := now.Add(rescueWindow)
		victim.rescueRequests[actorSlot] = &deadline
		return true, nil

	case protocol.LifePopOut:
		request := victim.rescueRequests[actorSlot]
		if victim.state != stateBubbled || actor.state != stateActive ||
			request == nil || !request.After(now) {
			return false, nil
		}
		victim.state = stateActive
		victim.bubbleSettled = false
		victim.respawnAsked = nil
		actorCopy := event.ActorObject
		l.clearTransient(victim)
		victim.completedRescuer = &actorCopy
		victim.completionUntil = now.Add(rescueWindow)
		return true, nil

	case protocol.LifeRescue:
		if event.SpecialRescue || victim.state != stateActive ||
			victim.completedRescuer == nil || *victim.completedRescuer != event.ActorObject ||
			!victim.completionUntil.After(now) {
			return false, nil
		}
		victim.completedRescuer = nil
		increment(&actor.score.RescueCount)
		return true, nil
	}
	return false, nil
}

// Standing reports whether one seat is still on its feet: an active character, one
// caught in a bubble that can still be rescued, or one briefly stunned by an item
// effect (a stunned seat is hittable, so it is alive -- see hittable). A kicked,
// dying, dead or respawning seat is not, and neither is one whose player left the
// round. A Captain keeps its team's appointment while it stands, bubble included.
func (l *BattleLife) Standing(slot uint8) bool {
	if !l.playable(slot) {
		return false
	}
	switch l.playerState(slot) {
	case stateActive, stateBubbled, stateStunned, stateStunRecovering:
		return true
	}
	return false
}

// Active reports whether one seat could take the Captaincy over: alive and free to
// act, which is what the client demands before it marks a successor. A seat caught
// in a bubble is deliberately not eligible -- the client's own succession skips it,
// so announcing one would leave both the old Captain and the bubbled seat marked.
func (l *BattleLife) Active(slot uint8) bool {
	if !l.playable(slot) {
		return false
	}
	switch l.playerState(slot) {
	case stateActive, stateStunned, stateStunRecovering:
		return true
	}
	return false
}

// playable reports whether a seat is bound to this round and still in it.
func (l *BattleLife) playable(slot uint8) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return int(slot) < maxRoomSlots && l.players[slot].objectID != 0 && !l.players[slot].gone
}

// playerState reads one seat's life state.
func (l *BattleLife) playerState(slot uint8) lifeState {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if int(slot) >= maxRoomSlots {
		return stateDead
	}
	return l.players[slot].state
}

// StateOf names one seat's life state for the debug stream. It exists so a dropped
// event can say what the tracker thought the seat was doing at the time.
func (l *BattleLife) StateOf(slot uint8) string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if slot >= maxRoomSlots {
		return "?"
	}
	switch l.players[slot].state {
	case stateActive:
		return "active"
	case stateBubbled:
		return "bubbled"
	case stateStunned:
		return "stunned"
	case stateStunRecovering:
		return "stunRecovering"
	case stateDying:
		return "dying"
	case stateDead:
		return "dead"
	case stateKicked:
		return "kicked"
	case stateRespawnWaiting:
		return "respawnWaiting"
	case stateRespawnOffered:
		return "respawnOffered"
	case stateRespawnConfirmed:
		return "respawnConfirmed"
	}
	return "?"
}

// hittable reports whether a seat may take a knock. A stunned seat can: a grenade
// or an item effect stuns first and the killing blow lands while the stun is still
// on, so refusing that knock left the seat stunned instead of bubbled or dying --
// and a kill that never lands is a point no team is ever credited for.
func hittable(state lifeState) bool {
	return state == stateActive || state == stateStunned || state == stateStunRecovering
}

// opposes reports whether two seats are enemies. A teamless round makes every
// other seat an enemy, which is why the team comparison alone cannot decide it.
func (l *BattleLife) opposes(a, b uint8) bool { return l.teamless || a != b }

// npcForward turns an unbound object in a sniper AI round into a plain
// pass-through: the client already applied the event, so the caller forwards it
// and no seat is credited. Ordinary rounds keep their validation error.
func (l *BattleLife) npcForward(err error) (bool, error) {
	if l.npcFeed {
		return false, nil
	}
	return false, err
}

// ApplyKick processes one kick event.
//
// The original tallies a Pang when the kicker confirms a successful kick on an
// opponent's settled bubble; other kinds only move state.
func (l *BattleLife) ApplyKick(sourceSlot uint8, event protocol.PeerKickEvent) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.npcRounds {
		if _, victimErr := l.find(event.Victim); victimErr != nil {
			// A bubble on an NPC is popped by a character, and the report names that
			// character. A confirmed pop scores its pang; the weapon case is the same
			// report a shot bubble uses, which the sniper battle scores as a special
			// kick, so nothing here depends on a pending kick request.
			if event.Kind == protocol.KickConfirmed && event.Succeeded {
				if actorSlot, err := l.find(event.Actor); err == nil {
					increment(&l.players[actorSlot].score.PangCount)
					return true, nil
				}
			}
			return false, nil
		}
	}
	if l.npcFeed {
		if _, err := l.find(event.Victim); err != nil {
			// A client-hosted NPC is not a seat: forward the report, never score it.
			return false, nil
		}
	}
	switch event.Kind {
	case protocol.KickHumiliationStart, protocol.KickHumiliationEnd:
		if _, err := l.find(event.Actor); err != nil {
			return l.npcForward(err)
		}
		if _, err := l.find(event.Victim); err != nil {
			return l.npcForward(err)
		}
		return true, nil

	case protocol.KickGotKicked:
		victimSlot, err := l.find(event.Victim)
		if err != nil {
			return l.npcForward(err)
		}
		if err := l.validateReporter(sourceSlot, event.Victim); err != nil {
			return false, err
		}
		victim := &l.players[victimSlot]
		if victim.state != stateBubbled {
			return false, nil
		}
		victim.state = stateKicked
		return true, nil

	case protocol.KickFailed, protocol.KickEnd:
		actorSlot, err := l.find(event.Actor)
		if err != nil {
			return l.npcForward(err)
		}
		if err := l.validateReporter(sourceSlot, event.Actor); err != nil {
			return false, err
		}
		l.players[actorSlot].kickTarget = nil
		return true, nil

	case protocol.KickStart:
		actorSlot, err := l.find(event.Actor)
		if err != nil {
			return l.npcForward(err)
		}
		victimSlot, err := l.find(event.Victim)
		if err != nil {
			return l.npcForward(err)
		}
		if err := l.validateReporter(sourceSlot, event.Actor); err != nil {
			return false, err
		}
		actor := &l.players[actorSlot]
		victim := &l.players[victimSlot]
		if !l.opposes(actor.team, victim.team) || victim.state != stateBubbled {
			return false, nil
		}
		victimObject := event.Victim
		actor.kickTarget = &victimObject
		actor.kickStyle = event.Style
		return true, nil
	}

	// 32794 try, 32795 confirmed, 32796 protected
	victimSlot, err := l.find(event.Victim)
	if err != nil {
		return l.npcForward(err)
	}
	actorSlot, err := l.find(event.Actor)
	if err != nil {
		return l.npcForward(err)
	}
	// The reference protocol splits reporter duties: contact attempts come from
	// the kicker, while the outcome (confirmed/protected) is reported by the
	// victim. Requiring the actor for every kind silently drops every real kill.
	expected := victimSlot
	if event.Kind == protocol.KickTry {
		expected = actorSlot
	}
	if sourceSlot != expected {
		return false, fmt.Errorf("kick event was not sent by its authenticated reporter")
	}
	victim := &l.players[victimSlot]
	actor := &l.players[actorSlot]
	if !l.opposes(actor.team, victim.team) {
		return false, fmt.Errorf("kick requires opposing teams")
	}
	if victim.state != stateBubbled || actor.state != stateActive {
		return false, nil
	}
	request := victim.kickRequests[actorSlot]
	pending := request != nil && request.After(l.now())
	switch event.Kind {
	case protocol.KickProtected:
		if !event.Succeeded || event.SpecialKick || !pending {
			return false, nil
		}
		victim.kickRequests[actorSlot] = nil
		return true, nil
	case protocol.KickConfirmed:
		// The sniper battle's client reports a bubble popped by a weapon as a
		// special kick: no contact attempt comes with it (the bubble was shot, not
		// kicked), so there is no pending request to match. That round credits the
		// pang; every other mode keeps refusing the report, so nothing else can
		// score differently.
		special := event.SpecialKick && l.specialKickScores
		if !event.Succeeded || (!pending && !special) {
			return false, nil
		}
		victim.state = stateKicked
		victim.kickRequests = [maxRoomSlots]*time.Time{}
		victim.rescueRequests = [maxRoomSlots]*time.Time{}
		increment(&actor.score.PangCount)
		return true, nil
	default: // KickTry
		deadline := l.now().Add(rescueWindow)
		victim.kickRequests[actorSlot] = &deadline
		victimObject := event.Victim
		actor.kickTarget = &victimObject
		return true, nil
	}
}

// RequestRespawn records a respawn request from either socket.
func (l *BattleLife) RequestRespawn(slot uint8, objectID uint32) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.validateReporter(slot, objectID); err != nil {
		return err
	}
	player := &l.players[slot]
	if player.state == stateRespawnWaiting || player.state == stateRespawnOffered ||
		player.state == stateRespawnConfirmed {
		return nil
	}
	now := l.now()
	if player.respawnAsked == nil || now.Sub(*player.respawnAsked) >= rescueWindow {
		asked := now
		player.respawnAsked = &asked
	}
	return nil
}

// BeginRespawn moves a downed player into the respawn wait.
func (l *BattleLife) BeginRespawn(slot uint8) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if slot >= maxRoomSlots {
		return false
	}
	player := &l.players[slot]
	if (player.state != stateDying && player.state != stateDead) ||
		player.respawnAsked == nil || l.now().Sub(*player.respawnAsked) >= rescueWindow {
		return false
	}
	player.state = stateRespawnWaiting
	return true
}

// OfferRespawn picks the spawn point and returns the victim object id.
func (l *BattleLife) OfferRespawn(slot uint8, spawnIndex uint32) (uint32, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if slot >= maxRoomSlots || l.players[slot].state != stateRespawnWaiting {
		return 0, fmt.Errorf("respawn offer requires a waiting player")
	}
	player := &l.players[slot]
	if !l.validMarker(player.team, spawnIndex) {
		return 0, fmt.Errorf("respawn offer is outside the team spawn group")
	}
	player.spawnIndex = spawnIndex
	player.state = stateRespawnOffered
	return player.objectID, nil
}

// ConfirmRespawn validates the client's confirmation.
func (l *BattleLife) ConfirmRespawn(slot uint8, objectID, spawnIndex uint32) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.validateReporter(slot, objectID); err != nil {
		return false, err
	}
	player := &l.players[slot]
	if player.state != stateRespawnOffered {
		return false, nil
	}
	if spawnIndex != player.spawnIndex {
		// The client answers with the marker it actually used. It is authoritative
		// for its own character, and refusing here would skip the S707 broadcast
		// that tells every observer the respawn finished, so adopt the marker and
		// only reject one that cannot be a spawn point at all -- nothing, in a
		// teamless round, where the client owns the point outright.
		if !l.teamless && !l.validMarker(player.team, spawnIndex) {
			return false, fmt.Errorf("respawn confirmation changed the selected spawn")
		}
		player.spawnIndex = spawnIndex
	}
	player.state = stateRespawnConfirmed
	return true, nil
}

// CompleteRespawn finishes the flow and returns the player to active play.
func (l *BattleLife) CompleteRespawn(slot uint8, objectID, spawnIndex uint32) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.validateReporter(slot, objectID); err != nil {
		return false, err
	}
	player := &l.players[slot]
	if player.state != stateRespawnConfirmed {
		return false, nil
	}
	if spawnIndex != player.spawnIndex {
		return false, fmt.Errorf("relayed respawn did not match this authorization")
	}
	player.state = stateActive
	player.bubbleSettled = false
	player.deadReported = false
	player.respawnAsked = nil
	l.clearTransient(player)
	return true, nil
}

// applyNpcVictim handles a life event whose victim is an NPC: only the character the
// report names as the actor can be scored. A pirate round's mobs live on the host's
// client, so these reports carry object ids this tracker never bound and used to be
// refused before they could count (2026-11-14).
func (l *BattleLife) applyNpcVictim(event protocol.PeerLifeEvent) (bool, error) {
	actorSlot, err := l.find(event.ActorObject)
	if err != nil {
		return false, nil
	}
	switch event.Kind {
	case protocol.LifeKnocked:
		// A mob whose bubble is knocked off by the hit that takes its last points
		// dies outright -- the pirate battle's super pang -- so the same report that
		// bubbles a healthy mob pops a finished one. Both score, on different
		// counters.
		if event.DirectDeath {
			increment(&l.players[actorSlot].score.PangCount)
			return true, nil
		}
		increment(&l.players[actorSlot].score.BubbleCount)
		return true, nil
	}
	return false, nil
}

// applyNpcActor handles a life event whose actor is an NPC: a mob knocked a seat into
// its bubble, so the seat changes state and nobody is credited. Without this the seat
// never reaches the bubbled state and the rescue that follows can never score.
func (l *BattleLife) applyNpcActor(sourceSlot uint8, victimSlot uint8, event protocol.PeerLifeEvent) (bool, error) {
	if event.Kind != protocol.LifeKnocked {
		return false, nil
	}
	if sourceSlot != victimSlot {
		return false, fmt.Errorf("life event was not sent by its authenticated reporter")
	}
	victim := &l.players[victimSlot]
	if !hittable(victim.state) {
		return false, nil
	}
	victim.state = stateBubbled
	victim.bubbleSettled = false
	victim.deadReported = false
	l.clearTransient(victim)
	return true, nil
}

// applyNpcFeed handles one report whose attacker is a client-hosted NPC on the
// sniper AI map. The NPC is not a score member, so only the seat's life state
// moves: a knockdown bubbles (or directly kills) the victim, a pop-out/rescue
// releases a bubbled seat, and every other event is passed through for the
// caller to forward. Returning a nil error is what lets the game connection
// carry the report to the other seats; relay traffic is already forwarded by the
// relay itself.
func (l *BattleLife) applyNpcFeed(sourceSlot uint8, victimSlot uint8, event protocol.PeerLifeEvent) (bool, error) {
	switch event.Kind {
	case protocol.LifeKnocked:
		if sourceSlot != victimSlot {
			return false, nil
		}
		victim := &l.players[victimSlot]
		if !hittable(victim.state) {
			return false, nil
		}
		if event.DirectDeath {
			victim.state = stateDying
		} else {
			victim.state = stateBubbled
		}
		victim.bubbleSettled = false
		victim.deadReported = false
		l.clearTransient(victim)
		return true, nil

	case protocol.LifePopOut, protocol.LifeRescue:
		// The map's NPCs also rescue a bubbled seat. Release the bubble here; the
		// NPC is not a score member, so this must not credit a rescue to anybody.
		if sourceSlot != victimSlot {
			return false, nil
		}
		victim := &l.players[victimSlot]
		if victim.state != stateBubbled {
			return false, nil
		}
		victim.state = stateActive
		victim.bubbleSettled = false
		victim.respawnAsked = nil
		l.clearTransient(victim)
		return true, nil
	}
	return false, nil
}
