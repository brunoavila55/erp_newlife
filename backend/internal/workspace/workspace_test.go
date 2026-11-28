package workspace

import (
	"testing"
	"time"
)

func day(s string) time.Time { t, _ := time.Parse(dayFmt, s); return t }

func TestEaster(t *testing.T) {
	for y, want := range map[int]string{2024: "2024-03-31", 2025: "2025-04-20", 2026: "2026-04-05", 2027: "2027-03-28"} {
		if got := easter(y).Format(dayFmt); got != want {
			t.Errorf("Páscoa %d = %s, quer %s", y, got, want)
		}
	}
	if !isHoliday(day("2026-04-03")) {
		t.Error("Sexta-feira Santa de 2026 não reconhecida")
	}
	if !isHoliday(day("2026-09-20")) || isHoliday(day("2026-02-17")) {
		t.Error("20 de setembro deve ser feriado; Carnaval não")
	}
}

func TestRotationInternal(t *testing.T) {
	// A partir de sexta 2026-04-03 (Sexta-feira Santa): feriado, domingo 05, domingo 12...
	got := rotationStarts(day("2026-04-03"), 1, 3, rotationDay(kindInterno))
	want := []string{"2026-04-03", "2026-04-05", "2026-04-12"}
	for i := range want {
		if got[i].Format(dayFmt) != want[i] {
			t.Fatalf("rodízio interno: %v", got)
		}
	}
	night := rotationStarts(day("2026-04-01"), 7, 2, rotationDay(kindNoturno))
	if night[1].Format(dayFmt) != "2026-04-08" {
		t.Fatalf("rodízio noturno: %v", night)
	}
}

func TestPlanName(t *testing.T) {
	cases := map[string]string{
		PlanName("SGB", 600, 24, 16990, true, "fisica", ""):     "SGB 600MB 24 MESES 169,90 + IP FIXO - COMBO + EDU + YOUPLAY",
		PlanName("BGE", 300, 1, 7990, false, "fisica", ""):      "BGE 300MB 1 MÊS 79,90",
		PlanName("PFU", 1000, 12, 29990, false, "juridica", ""): "PFU 1000MB 12 MESES 299,90 - PES JUR",
		PlanName("SGB", 500, 12, 9990, false, "outro", "rural"): "SGB 500MB 12 MESES 99,90 - RURAL",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("%q != %q", got, want)
		}
	}
}

func TestExpandMonthly(t *testing.T) {
	start := time.Date(2026, 1, 31, 10, 0, 0, 0, saoPaulo)
	e := Event{ID: 1, StartsAt: start, EndsAt: start.Add(time.Hour), Recurrence: "semanal"}
	occ := expand(e, start, start.AddDate(0, 0, 21))
	if len(occ) != 4 {
		t.Fatalf("semanal: %d ocorrências", len(occ))
	}
}
