package main

import (
	"slices"
	"strconv"
)

// tier is the place of a device in the hierarchy of the network.
type tier int

const (
	other tier = iota // TV and anything else
	core
	distribution
	servers // where the monitoring server is connected
	central // wifi controllers and firewalls
	access
	accessPoE
	powered // access points and cameras
)

// uplinks gives what each tier is connected to: the first of these tiers that
// has devices. Redundant tiers are connected to all of them.
var uplinks = map[tier][]tier{
	distribution: {core},
	servers:      {core, distribution},
	central:      {core, distribution},
	access:       {distribution, core},
	accessPoE:    {distribution, core},
	powered:      {accessPoE, access, distribution, core},
	other:        {access, accessPoE, distribution, core},
}

func (t tier) redundant() bool { return t == distribution || t == servers || t == central }

// ranks orders the tiers from the closest to the server.
var ranks = map[tier]int{servers: 0, core: 1, distribution: 2, central: 3, access: 4, accessPoE: 5, other: 6, powered: 7}

// wire connects the devices, and returns those next to the monitoring server.
// The links typed in the application come first. The others are plausible, and
// always the same for the same devices.
func wire(devices []*device, cables [][2]*device) (roots []*device) {
	tiers := map[tier][]*device{}
	for _, d := range devices {
		tiers[d.tier] = append(tiers[d.tier], d)
	}
	connect := func(a, b *device) {
		if !slices.Contains(a.links, b) {
			a.links, b.links = append(a.links, b), append(b.links, a)
		}
	}
	for _, c := range cables {
		connect(c[0], c[1])
		c[0].known, c[1].known = true, true
	}
	suppose := func(i int, d *device) {
		for _, t := range uplinks[d.tier] {
			candidates := tiers[t]
			if len(candidates) == 0 {
				continue
			}
			if d.tier.redundant() {
				d.uplinks = append(d.uplinks, candidates...)
			} else {
				d.uplinks = append(d.uplinks, candidates[number(d.name, i)%len(candidates)])
			}
			break
		}
		for _, u := range d.uplinks {
			connect(d, u)
		}
	}
	for i, d := range devices {
		if !d.known {
			suppose(i, d)
		}
	}
	for i, d := range tiers[core] {
		if i > 0 && (!d.known || !tiers[core][i-1].known) {
			connect(d, tiers[core][i-1])
		}
	}
	reached := map[*device]bool{}
	reach := func(d *device) {
		reached[d] = true
		for queue := []*device{d}; len(queue) > 0; queue = queue[1:] {
			for _, n := range queue[0].links {
				if !reached[n] {
					reached[n] = true
					queue = append(queue, n)
				}
			}
		}
	}
	chosen := slices.ContainsFunc(devices, func(d *device) bool { return d.root })
	for _, d := range devices {
		// Without its upper tiers, a device is directly connected to the server.
		if d.root || !chosen && (d.tier == servers || len(tiers[servers]) == 0 && !d.known && len(d.uplinks) == 0) {
			roots = append(roots, d)
			reach(d)
		}
	}
	// The typed links may stop halfway: the device closest to the server then
	// gets the rest of the way.
	order := make([]int, len(devices))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return ranks[devices[a].tier] - ranks[devices[b].tier] })
	for _, i := range order {
		d := devices[i]
		if reached[d] {
			continue
		}
		if d.known {
			suppose(i, d)
		}
		if !slices.ContainsFunc(d.links, func(n *device) bool { return reached[n] }) {
			roots = append(roots, d)
		}
		reach(d)
	}
	return roots
}

// number gives the final number of a name, counted from 0. Unlike a rank, it
// does not change when other devices are added.
func number(name string, fallback int) int {
	start := len(name)
	for start > 0 && name[start-1] >= '0' && name[start-1] <= '9' {
		start--
	}
	n, err := strconv.Atoi(name[start:])
	if err != nil {
		return fallback
	}
	return max(n-1, 0)
}
