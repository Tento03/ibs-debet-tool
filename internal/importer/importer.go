package importer

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"ibs-debet-tool/internal/config"
	"ibs-debet-tool/internal/ibs"

	"github.com/xuri/excelize/v2"
)

type Issue struct {
	Seq       int    `json:"seq,omitempty"`
	SourceRow int    `json:"source_row,omitempty"`
	Level     string `json:"level"` // "error" | "warning"
	Field     string `json:"field,omitempty"`
	Message   string `json:"message"`
}

type SupplierSummary struct {
	SupID    string `json:"sup_id"`
	Count    int    `json:"count"`
	TotalAmt int64  `json:"total_amt"`
}

type NominalSummary struct {
	Amt      int64 `json:"amt"`
	Count    int   `json:"count"`
	TotalAmt int64 `json:"total_amt"`
}

type ParseResult struct {
	Rows            []ibs.Row         `json:"rows"`
	Issues          []Issue           `json:"issues"`
	ExpectedRows    int               `json:"expected_rows"`
	ExpectedTotal   int64             `json:"expected_total"`
	SupplierSummary []SupplierSummary `json:"supplier_summary"`
	NominalSummary  []NominalSummary  `json:"nominal_summary"`
	HasErrors       bool              `json:"has_errors"`
}

type sheetData struct {
	name string
	rows [][]string
}

// Parse membaca file .csv atau .xlsx menggunakan pemetaan kolom (termasuk alias) dari profil cabang (F-01..F-03).
func Parse(fileName string, data []byte, branch config.Branch) (*ParseResult, error) {
	if len(branch.ColumnMapping) == 0 {
		return nil, fmt.Errorf("profil cabang %q belum memiliki column_mapping", branch.Name)
	}

	ext := strings.ToLower(filepath.Ext(fileName))
	var sheets []sheetData
	var err error
	switch ext {
	case ".csv":
		var rows [][]string
		rows, err = readCSV(data)
		sheets = []sheetData{{name: "CSV", rows: rows}}
	case ".xlsx":
		sheets, err = readXLSXSheets(data)
	default:
		return nil, fmt.Errorf("format file %q tidak didukung; gunakan .csv atau .xlsx", ext)
	}
	if err != nil {
		return nil, err
	}

	var firstErr error
	for _, sh := range sheets {
		res, err := normalizeAndValidate(sh.rows, branch)
		if err == nil {
			return res, nil
		}
		if firstErr == nil {
			firstErr = fmt.Errorf("sheet %q: %w", sh.name, err)
		}
	}
	return nil, firstErr
}

func readCSV(data []byte) ([][]string, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}) // hapus UTF-8 BOM
	comma := detectCSVDelimiter(data)
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = comma
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true

	var out [][]string
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("gagal membaca CSV: %w", err)
		}
		out = append(out, rec)
	}
	return out, nil
}

func detectCSVDelimiter(data []byte) rune {
	sample := string(data)
	lines := strings.Split(sample, "\n")
	if len(lines) > 10 {
		lines = lines[:10]
	}
	joined := strings.Join(lines, "\n")
	counts := map[rune]int{
		',':  strings.Count(joined, ","),
		';':  strings.Count(joined, ";"),
		'\t': strings.Count(joined, "\t"),
	}
	best := ','
	bestCount := counts[',']
	for _, delim := range []rune{';', '\t'} {
		if counts[delim] > bestCount {
			best = delim
			bestCount = counts[delim]
		}
	}
	return best
}

func readXLSXSheets(data []byte) ([]sheetData, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("gagal membaca XLSX: %w", err)
	}
	defer func() { _ = f.Close() }()

	names := f.GetSheetList()
	if len(names) == 0 {
		return nil, errors.New("file XLSX tidak memiliki sheet")
	}
	out := make([]sheetData, 0, len(names))
	for _, name := range names {
		// RawCellValue=true menjaga nilai serial tanggal Excel tetap berupa angka mentah untuk dinormalisasi (F-01).
		rows, err := f.GetRows(name, excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, fmt.Errorf("gagal membaca sheet %q: %w", name, err)
		}
		out = append(out, sheetData{name: name, rows: rows})
	}
	return out, nil
}

func normalizeHeader(s string) string {
	fields := strings.Fields(strings.ToUpper(strings.TrimSpace(s)))
	return strings.Join(fields, " ")
}

func normalizeAndValidate(rawRows [][]string, branch config.Branch) (*ParseResult, error) {
	requiredCanonical := []string{"cha_id", "tgl", "amt"}
	if len(branch.ColumnMapping["sup_id"]) > 0 || len(branch.AllowedSuppliers) != 1 {
		requiredCanonical = append(requiredCanonical, "sup_id")
	}

	// Cari baris header dengan mencocokkan daftar alias kolom di profil (F-01, F-02).
	headerIdx := -1
	colIdx := map[string]int{}
	noColIdx := -1
	for idx, row := range rawRows {
		if isRowEmpty(row) {
			continue
		}
		headerMap := map[string]int{}
		for cIdx, cell := range row {
			norm := normalizeHeader(cell)
			if norm != "" {
				if _, exists := headerMap[norm]; !exists {
					headerMap[norm] = cIdx
				}
			}
		}
		matched := map[string]int{}
		for canonical, candidates := range branch.ColumnMapping {
			for _, candidate := range candidates {
				if pos, ok := headerMap[normalizeHeader(candidate)]; ok {
					matched[canonical] = pos
					break
				}
			}
		}
		allReq := true
		for _, req := range requiredCanonical {
			if _, ok := matched[req]; !ok {
				allReq = false
				break
			}
		}
		if allReq {
			headerIdx = idx
			colIdx = matched
			if pos, hasNo := headerMap["NO"]; hasNo {
				noColIdx = pos
			}
			break
		}
	}

	if headerIdx == -1 {
		expected := make([]string, 0, len(requiredCanonical))
		for _, req := range requiredCanonical {
			expected = append(expected, fmt.Sprintf("%s=%v", req, []string(branch.ColumnMapping[req])))
		}
		var samples []string
		for idx, row := range rawRows {
			if isRowEmpty(row) {
				continue
			}
			var cells []string
			for _, c := range row {
				if t := strings.TrimSpace(c); t != "" {
					cells = append(cells, t)
				}
			}
			samples = append(samples, fmt.Sprintf("baris %d: %v", idx+1, cells))
			if len(samples) >= 5 {
				break
			}
		}
		return nil, fmt.Errorf("baris header tidak ditemukan; profil %q mencari [%s]. Contoh isi file: %s",
			branch.Name, strings.Join(expected, ", "), strings.Join(samples, " | "))
	}

	allowedSup := map[string]bool{}
	for _, s := range branch.AllowedSuppliers {
		allowedSup[strings.ToUpper(strings.TrimSpace(s))] = true
	}

	res := &ParseResult{}
	seenKeys := map[ibs.Key]int{}
	supAgg := map[string]*SupplierSummary{}
	amtAgg := map[int64]*NominalSummary{}

	seq := 0
	for rIdx := headerIdx + 1; rIdx < len(rawRows); rIdx++ {
		raw := rawRows[rIdx]
		if isRowEmpty(raw) {
			continue
		}
		// Abaikan baris footer/total bila tabel punya kolom NO dan nilai NO bukan angka positif.
		if noColIdx >= 0 {
			noRaw := ""
			if noColIdx < len(raw) {
				noRaw = strings.TrimSpace(raw[noColIdx])
			}
			if n, err := strconv.Atoi(noRaw); err != nil || n <= 0 {
				continue
			}
		}
		seq++
		sourceRow := rIdx + 1

		chaID := strings.ToUpper(cellAt(raw, colIdx, "cha_id"))
		tglRaw := cellAt(raw, colIdx, "tgl")
		amtRaw := cellAt(raw, colIdx, "amt")
		remark := cellAt(raw, colIdx, "remark")

		var supID string
		if _, hasSup := colIdx["sup_id"]; hasSup {
			supID = normalizeSupplierID(cellAt(raw, colIdx, "sup_id"))
		} else if len(branch.AllowedSuppliers) == 1 {
			supID = strings.ToUpper(strings.TrimSpace(branch.AllowedSuppliers[0]))
		}

		if chaID == "" {
			res.addError(seq, sourceRow, "cha_id", "cha_id (NO RANGKA) kosong")
		} else if utf8.RuneCountInString(chaID) > 20 {
			res.addError(seq, sourceRow, "cha_id", "cha_id maksimal 20 karakter (VARCHAR(20) di InsertSlDcs)")
		}
		if supID == "" {
			res.addError(seq, sourceRow, "sup_id", "sup_id kosong")
		} else if utf8.RuneCountInString(supID) > 20 {
			res.addError(seq, sourceRow, "sup_id", "sup_id maksimal 20 karakter (VARCHAR(20) di InsertSlDcs)")
		} else if len(allowedSup) > 0 && !allowedSup[supID] {
			res.addError(seq, sourceRow, "sup_id", fmt.Sprintf("supplier %q tidak diizinkan pada profil %s", supID, branch.Name))
		}
		if utf8.RuneCountInString(remark) > 255 {
			res.addError(seq, sourceRow, "remark", "remark maksimal 255 karakter (VARCHAR(255) di InsertSlDcs)")
		}

		tglNorm, tglErr := normalizeDate(tglRaw)
		if tglErr != nil {
			res.addError(seq, sourceRow, "tgl", fmt.Sprintf("tanggal %q tidak valid: %v", tglRaw, tglErr))
		}

		amtVal, amtErr := parseAmount(amtRaw)
		if amtErr != nil {
			res.addError(seq, sourceRow, "amt", fmt.Sprintf("nominal %q tidak valid: %v", amtRaw, amtErr))
		} else if amtVal > 999999999999 {
			amtErr = errors.New("melebihi batas DECIMAL(14,2)")
			res.addError(seq, sourceRow, "amt", "nominal melebihi batas 12 digit (DECIMAL(14,2) di InsertSlDcs)")
		}

		subID2 := 0
		if branch.SubID == 7 || branch.SubID == 203 {
			rawSub2 := cellAt(raw, colIdx, "sub_id2")
			if rawSub2 == "" {
				if branch.SubID2 > 0 {
					subID2 = branch.SubID2
				} else {
					res.addError(seq, sourceRow, "sub_id2", fmt.Sprintf("sub_id2 wajib diisi untuk sub_id %d", branch.SubID))
				}
			} else if utf8.RuneCountInString(rawSub2) > 3 {
				res.addError(seq, sourceRow, "sub_id2", "sub_id2 maksimal 3 karakter (VARCHAR(3) di InsertSlDcs)")
			} else if v, err := strconv.Atoi(rawSub2); err == nil {
				subID2 = v
			} else {
				res.addError(seq, sourceRow, "sub_id2", fmt.Sprintf("sub_id2 %q bukan angka", rawSub2))
			}
		}

		subID3 := 0
		if branch.SubID >= 1 && branch.SubID <= 3 {
			rawSub3 := cellAt(raw, colIdx, "sub_id3")
			if rawSub3 == "" {
				res.addError(seq, sourceRow, "sub_id3", "sub_id3 wajib diisi untuk sub_id 1-3 (Jenis Supplier)")
			} else if utf8.RuneCountInString(rawSub3) > 255 {
				res.addError(seq, sourceRow, "sub_id3", "sub_id3 maksimal 255 karakter (VARCHAR(255) di InsertSlDcs)")
			} else if v, err := strconv.Atoi(rawSub3); err == nil {
				subID3 = v
			} else {
				res.addError(seq, sourceRow, "sub_id3", fmt.Sprintf("sub_id3 %q bukan angka", rawSub3))
			}
		}

		row := ibs.Row{
			Seq:    seq,
			Tgl:    tglNorm,
			SupID:  supID,
			SubID:  branch.SubID,
			SubID2: subID2,
			SubID3: subID3,
			ChaID:  chaID,
			Amt:    amtVal,
			PerPPN: branch.PerPPN,
			Remark: remark,
		}
		res.Rows = append(res.Rows, row)
		res.ExpectedRows++
		if amtErr == nil {
			res.ExpectedTotal += amtVal
			if _, ok := supAgg[supID]; !ok {
				supAgg[supID] = &SupplierSummary{SupID: supID}
			}
			supAgg[supID].Count++
			supAgg[supID].TotalAmt += amtVal

			if _, ok := amtAgg[amtVal]; !ok {
				amtAgg[amtVal] = &NominalSummary{Amt: amtVal}
			}
			amtAgg[amtVal].Count++
			amtAgg[amtVal].TotalAmt += amtVal
		}

		if chaID != "" && supID != "" && amtErr == nil {
			key := row.Key()
			if prevSeq, dup := seenKeys[key]; dup {
				res.addError(seq, sourceRow, "duplicate", fmt.Sprintf("baris ganda di dalam file (kunci F-06 sama dengan seq %d)", prevSeq))
			} else {
				seenKeys[key] = seq
			}
		}
	}

	if res.ExpectedRows == 0 {
		return nil, errors.New("tidak ada baris data setelah baris header")
	}

	for _, s := range supAgg {
		res.SupplierSummary = append(res.SupplierSummary, *s)
	}
	sort.Slice(res.SupplierSummary, func(i, j int) bool {
		return res.SupplierSummary[i].SupID < res.SupplierSummary[j].SupID
	})

	for _, a := range amtAgg {
		res.NominalSummary = append(res.NominalSummary, *a)
	}
	sort.Slice(res.NominalSummary, func(i, j int) bool {
		return res.NominalSummary[i].Amt < res.NominalSummary[j].Amt
	})

	return res, nil
}

func (r *ParseResult) addError(seq, sourceRow int, field, msg string) {
	r.HasErrors = true
	r.Issues = append(r.Issues, Issue{
		Seq:       seq,
		SourceRow: sourceRow,
		Level:     "error",
		Field:     field,
		Message:   msg,
	})
}

func isRowEmpty(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func cellAt(row []string, colIdx map[string]int, canonical string) string {
	idx, ok := colIdx[canonical]
	if !ok || idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

// normalizeSupplierID mengekstrak kode supplier dari format seperti "INT130100044 - AKSESORIS".
func normalizeSupplierID(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if code, _, ok := strings.Cut(s, " - "); ok {
		return strings.TrimSpace(code)
	}
	return s
}

// normalizeDate menormalisasi tanggal (termasuk serial Excel) ke YYYY-MM-DD tanpa validasi periode (F-01).
func normalizeDate(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("tanggal kosong")
	}

	if serial, err := strconv.ParseFloat(s, 64); err == nil && serial >= 1 && serial < 200000 {
		t, err := excelize.ExcelDateToTime(serial, false)
		if err == nil {
			return t.Format("2006-01-02"), nil
		}
	}

	layouts := []string{
		"2006-01-02",
		"2006/01/02",
		"02/01/2006",
		"02-01-2006",
		"2/1/2006",
		"2-1-2006",
		"02-Jan-2006",
		"2-Jan-2006",
		"02 Jan 2006",
		"2006-01-02 15:04:05",
		"02/01/2006 15:04:05",
		"02-01-2006 15:04:05",
		"01-02-06",
		"01/02/06",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	return "", errors.New("format tanggal tidak dikenali")
}

// parseAmount membaca nominal rupiah/angka menjadi integer positif.
func parseAmount(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("nominal kosong")
	}
	upper := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(strings.ToUpper(s), "RP"), "IDR"))

	if idx := strings.LastIndexAny(upper, ".,"); idx != -1 {
		frac := upper[idx+1:]
		if len(frac) > 0 && len(frac) <= 2 && !strings.ContainsAny(frac, ".,") {
			intPart := strings.ReplaceAll(strings.ReplaceAll(upper[:idx], ".", ""), ",", "")
			val, err := strconv.ParseFloat(intPart+"."+frac, 64)
			if err != nil {
				return 0, errors.New("bukan angka valid")
			}
			if val <= 0 || math.IsNaN(val) || math.IsInf(val, 0) {
				return 0, errors.New("nominal harus lebih dari 0")
			}
			rounded := int64(math.Round(val))
			if math.Abs(val-float64(rounded)) > 1e-6 {
				return 0, errors.New("nominal harus bilangan bulat")
			}
			return rounded, nil
		}
	}

	clean := strings.ReplaceAll(strings.ReplaceAll(upper, ".", ""), ",", "")
	val, err := strconv.ParseInt(clean, 10, 64)
	if err != nil {
		return 0, errors.New("bukan angka bulat valid")
	}
	if val <= 0 {
		return 0, errors.New("nominal harus lebih dari 0")
	}
	return val, nil
}
