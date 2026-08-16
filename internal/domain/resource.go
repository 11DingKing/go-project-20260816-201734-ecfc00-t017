package domain

import (
	"errors"
	"fmt"
)

// Urgency ranks the emergency level of a patrol task. Higher values win
// resource locks when several patrol teams contend for the same vehicle or
// batch of supplies.
type Urgency int

const (
	UrgencyRoutine Urgency = iota + 1
	UrgencyImportant
	UrgencyUrgent
	UrgencyCritical
)

func (u Urgency) String() string {
	switch u {
	case UrgencyRoutine:
		return "routine"
	case UrgencyImportant:
		return "important"
	case UrgencyUrgent:
		return "urgent"
	case UrgencyCritical:
		return "critical"
	default:
		return "unknown"
	}
}

// Zone is a management area (管护片区). When Online is false the zone is in a
// network outage and patrol records must be cached locally first.
type Zone struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Online bool   `json:"online"`
}

// Watchtower is a 瞭望塔 that detects fire or boundary-violation signals.
type Watchtower struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	ZoneID string `json:"zone_id"`
}

// SupplyItem enumerates the fire-prevention supply kinds tracked per depot.
type SupplyItem string

const (
	ItemExtinguisher SupplyItem = "extinguisher"
	ItemFuel         SupplyItem = "fuel"
	ItemRope         SupplyItem = "rope"
)

// SupplyDepot is a 防火物资库. Stock is the on-hand quantity per item and
// SafetyLine is the minimum safe quantity; dropping to or below it triggers an
// automatic requisition.
type SupplyDepot struct {
	ID         string             `json:"id"`
	Name       string             `json:"name"`
	ZoneID     string             `json:"zone_id"`
	Stock      map[SupplyItem]int `json:"stock"`
	SafetyLine map[SupplyItem]int `json:"safety_line"`
}

// BelowSafetyLine returns the items whose stock has reached or fallen below the
// safety line.
func (d *SupplyDepot) BelowSafetyLine() []SupplyItem {
	var out []SupplyItem
	for item, qty := range d.Stock {
		if line, ok := d.SafetyLine[item]; ok && qty <= line {
			out = append(out, item)
		}
	}
	return out
}

// Consume reduces the on-hand stock of item by n. It returns an error if the
// depot does not have enough stock, leaving the depot unchanged.
func (d *SupplyDepot) Consume(item SupplyItem, n int) error {
	if n < 0 {
		return errors.New("consume: negative quantity")
	}
	if d.Stock[item] < n {
		return fmt.Errorf("insufficient %s stock: have %d want %d", item, d.Stock[item], n)
	}
	d.Stock[item] -= n
	return nil
}

// Ranger is an ecological forest ranger (生态护林员).
type Ranger struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	ZoneID string `json:"zone_id"`
	TeamID string `json:"team_id"`
}

// Vehicle is a patrol inspection vehicle (巡检车).
type Vehicle struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	ZoneID string `json:"zone_id"`
}

// PatrolTeam groups rangers for a patrol. The 双人成组 rule requires exactly two
// members before the team can be assigned to a task.
type PatrolTeam struct {
	ID      string   `json:"id"`
	ZoneID  string   `json:"zone_id"`
	Members []Ranger `json:"members"`
}

// IsValid reports whether the team satisfies the two-person rule.
func (t PatrolTeam) IsValid() bool {
	return len(t.Members) == 2
}
