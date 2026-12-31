package alerts

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Message is one notification, as the service worker reads it
// (web/public/sw.js).
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	// Tag makes a message replace the previous one on the same subject.
	Tag string `json:"tag"`
	URL string `json:"url"`
	// Important messages stay on screen until someone touches them.
	Important bool `json:"important"`
	// urgent messages wake a sleeping phone up.
	urgent bool
}

// most is how many outages of the same moment get a message each.
const most = 3

// Messages writes the part of the news that a person wants. wanted tells
// whether a device matters to them.
func (n News) Messages(wanted func(id int64) bool) []Message {
	out := n.write(wanted)
	for i := range out {
		out[i].urgent = n.Kind != Up
	}
	return out
}

func (n News) write(wanted func(id int64) bool) []Message {
	var list []Outage
	for _, o := range n.Outages {
		if o.DeviceID == 0 || slices.ContainsFunc(append([]int64{o.DeviceID}, o.Behind...), wanted) {
			list = append(list, o)
		}
	}
	title := func(text string) string {
		if n.Production && n.Kind != Up {
			return "PRODUCTION · " + text
		}
		return text
	}
	important := n.Production && n.Kind != Up
	switch n.Kind {
	case Silent:
		return []Message{{Title: title("Le site ne répond plus"), Tag: "site", URL: "/suivi", Important: important,
			Body: "Plus de nouvelles de l'instance locale depuis " + clock(n.Since, n.Timezone) + ". Internet, l'électricité ou le serveur est peut-être coupé sur place."}}
	case Heard:
		body := "Aucune panne en cours."
		if len(list) > 0 {
			body = plural(len(list), "panne en cours", "pannes en cours") + " : " + names(list) + "."
		}
		return []Message{{Title: title("Le site répond à nouveau"), Body: body, Tag: "site", URL: "/suivi", Important: important && len(list) > 0}}
	}
	if len(list) == 0 {
		return nil
	}
	if len(list) > most || n.Summary {
		m := Message{Body: names(list) + ".", Tag: "summary-" + string(n.Kind), URL: "/suivi", Important: important}
		switch n.Kind {
		case Up:
			m.Title = fmt.Sprintf("%d équipements rétablis", len(list))
		case Reminder:
			m.Title = title(fmt.Sprintf("%d pannes durent encore", len(list)))
		default:
			m.Title = title(fmt.Sprintf("%d pannes", len(list)))
		}
		return []Message{m}
	}
	var out []Message
	for _, o := range list {
		m := Message{Tag: fmt.Sprintf("device-%d", o.DeviceID), URL: fmt.Sprintf("/?device=%d", o.DeviceID), Important: important}
		since := "Depuis " + clock(o.Since, n.Timezone) + "."
		behind := ""
		if len(o.Behind) > 0 {
			behind = plural(len(o.Behind), "équipement injoignable", "équipements injoignables") + ". "
		}
		if o.DeviceID == 0 {
			m.URL = "/suivi"
			m.Title, m.Body = title("Supervision aveugle"), "Les équipements raccordés au serveur ne répondent plus. "+since
			if n.Kind == Up {
				m.Title, m.Body = "La supervision fonctionne à nouveau", "Coupée pendant "+lasted(o)+"."
			}
			out = append(out, m)
			continue
		}
		switch n.Kind {
		case Up:
			m.Title, m.Body = o.Name+" rétabli", "Panne de "+lasted(o)+"."
		case Reminder:
			m.Title, m.Body = title(o.Name+" toujours en panne"), behind+since
		default:
			m.Title, m.Body = title(o.Name+" en panne"), behind+since
		}
		out = append(out, m)
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// names lists the first ones: a notification shows few lines.
func names(list []Outage) string {
	var out []string
	for i, o := range list {
		if i == 5 {
			out = append(out, fmt.Sprintf("et %d de plus", len(list)-i))
			break
		}
		name := o.Name
		if o.DeviceID == 0 {
			name = "supervision aveugle"
		}
		if len(o.Behind) > 0 {
			name += fmt.Sprintf(" (+%d)", len(o.Behind))
		}
		out = append(out, name)
	}
	return strings.Join(out, ", ")
}

func clock(at time.Time, timezone string) string {
	if zone, err := time.LoadLocation(timezone); err == nil {
		at = at.In(zone)
	}
	return at.Format("15:04")
}

func lasted(o Outage) string {
	minutes := int(o.Back.Sub(o.Since).Minutes())
	switch {
	case minutes < 1:
		return "moins d'une minute"
	case minutes < 60:
		return fmt.Sprintf("%d min", minutes)
	}
	return fmt.Sprintf("%d h %02d", minutes/60, minutes%60)
}
