package collector

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"syscall"
	"time"

	"github.com/gosnmp/gosnmp"
)

// snmpTimeout is how long a device has to answer a request, sent twice at most.
const snmpTimeout = 2 * time.Second

// maxWalk bounds a table, against a device that never ends its answer.
const maxWalk = 50_000

// DialSNMP starts a session in SNMP v2c. Only the reading requests of the
// library are used.
func DialSNMP(ctx context.Context, to netip.Addr, community string) (Session, error) {
	return DialSNMPPort(ctx, netip.AddrPortFrom(to, 161), community)
}

// DialSNMPPort is DialSNMP on another port than the usual one.
func DialSNMPPort(ctx context.Context, to netip.AddrPort, community string) (Session, error) {
	c := &gosnmp.GoSNMP{
		Target: to.Addr().String(), Port: to.Port(), Transport: "udp", Community: community, Version: gosnmp.Version2c,
		Context: ctx, Timeout: snmpTimeout, Retries: 1, MaxOids: gosnmp.MaxOids,
		// A large table goes in several answers, none of them cut into fragments.
		MaxRepetitions: 20,
	}
	if err := c.Connect(); err != nil {
		return nil, err
	}
	return session{c}, nil
}

type session struct{ c *gosnmp.GoSNMP }

func (s session) Close() { _ = s.c.Conn.Close() }

func (s session) Get(oids ...string) ([]Value, error) {
	res, err := s.c.Get(oids)
	if err != nil {
		return nil, err
	}
	if res.Error != gosnmp.NoError && res.Error != gosnmp.NoSuchName {
		return nil, errors.New("SNMP error: " + res.Error.String())
	}
	return values(res.Variables), nil
}

func (s session) Walk(root string) ([]Value, error) {
	var list []gosnmp.SnmpPDU
	err := s.c.BulkWalk(root, func(v gosnmp.SnmpPDU) error {
		if len(list) >= maxWalk {
			return errors.New("table too long")
		}
		list = append(list, v)
		return nil
	})
	// Some devices do not sort their table of neighbours: what came is right.
	if err != nil && (len(list) == 0 || !strings.HasPrefix(err.Error(), "OID not increasing")) {
		return nil, err
	}
	return values(list), nil
}

func values(list []gosnmp.SnmpPDU) []Value {
	out := make([]Value, 0, len(list))
	for _, v := range list {
		x := Value{OID: strings.TrimPrefix(v.Name, ".")}
		switch v.Type {
		case gosnmp.NoSuchObject, gosnmp.NoSuchInstance, gosnmp.EndOfMibView, gosnmp.Null:
			continue
		case gosnmp.OctetString:
			x.Text, _ = v.Value.([]byte)
		case gosnmp.ObjectIdentifier:
			ref, _ := v.Value.(string)
			x.Ref = strings.TrimPrefix(ref, ".")
		case gosnmp.Integer, gosnmp.Counter32, gosnmp.Gauge32, gosnmp.TimeTicks, gosnmp.Counter64, gosnmp.Uinteger32:
			if n := gosnmp.ToBigInt(v.Value); n.IsUint64() {
				x.Number = n.Uint64()
			}
		default:
			slog.Debug("unexpected type of SNMP value", "oid", x.OID, "type", v.Type.String())
			continue
		}
		out = append(out, x)
	}
	return out
}

// explainSNMP says in French why a reading failed. The error itself is never
// shown: a library could write the community in it.
func explainSNMP(err error) string {
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return "SNMP n'est pas activé sur cet équipement."
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "Le serveur n'a pas de route vers cette adresse."
	case errors.Is(err, errNotSNMP):
		return "Il répond en SNMP, mais sans donner d'information : vérifie les droits de la communauté."
	}
	return "Pas de réponse en SNMP : communauté incorrecte, SNMP désactivé, ou serveur non autorisé sur l'équipement."
}
