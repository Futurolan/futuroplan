package inventory

import (
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// Table is a CSV file: its header and its lines.
type Table struct {
	Header []string
	Rows   []Row
}

// Row is one line of the file, with its number as shown by a text editor.
type Row struct {
	Line  int
	Cells []string
}

func (r Row) cell(i int) string {
	if i < 0 || i >= len(r.Cells) {
		return ""
	}
	return tidy(r.Cells[i])
}

// ParseCSV reads a UTF-8 file separated by commas or semicolons.
func ParseCSV(text string) (Table, error) {
	text = strings.TrimPrefix(text, "\ufeff")
	if !utf8.ValidString(text) {
		return Table{}, Refuse("Le fichier n'est pas en UTF-8. Depuis Google Sheets : Fichier, Télécharger, CSV.")
	}
	first, _, _ := strings.Cut(strings.TrimLeft(text, "\r\n"), "\n")
	r := csv.NewReader(strings.NewReader(text))
	if strings.Count(first, ";") > strings.Count(first, ",") {
		r.Comma = ';'
	}
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	var t Table
	for {
		cells, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				return Table{}, Refuse("Fichier CSV illisible à la ligne %d.", pe.Line)
			}
			return Table{}, err
		}
		line, _ := r.FieldPos(0)
		if t.Header == nil {
			for _, c := range cells {
				t.Header = append(t.Header, tidy(c))
			}
			continue
		}
		if strings.TrimSpace(strings.Join(cells, "")) != "" {
			t.Rows = append(t.Rows, Row{line, cells})
		}
	}
	if len(t.Rows) == 0 {
		return Table{}, Refuse("Le fichier est vide, ou n'a que sa ligne de titres.")
	}
	if len(t.Rows) > 5000 {
		return Table{}, Refuse("Le fichier dépasse 5 000 lignes.")
	}
	return t, nil
}
