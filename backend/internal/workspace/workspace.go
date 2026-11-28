// Package workspace reúne os módulos de trabalho do setor vindos do TIIV:
// tarefas, tickets (inclusive os abertos sem login e os pedidos de plano),
// calendário, plantão, técnicos externos, avisos, links, painel e modo TV.
// Os dados são sempre do setor em vista (plataforma.Server.Setor).
package workspace

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"newlife-erp/internal/modulos"
	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/web"
)

type App struct {
	DB *pgxpool.Pool
	P  *plataforma.Server
	// Limites para as rotas públicas (tela de acesso).
	ticketLimit plataforma.Limitador
	planLimit   plataforma.Limitador
}

var saoPaulo = func() *time.Location {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return time.FixedZone("BRT", -3*3600)
	}
	return loc
}()

func Register(p *plataforma.Server) *App {
	a := &App{DB: p.DB, P: p,
		ticketLimit: plataforma.NovoLimitador(5, 10*time.Minute),
		planLimit:   plataforma.NovoLimitador(20, 10*time.Minute),
	}
	acc := func(m string) plataforma.Acesso { return plataforma.Acesso{Modulo: m} }
	adm := func(m string) plataforma.Acesso { return plataforma.Acesso{Modulo: m, Papel: modulos.PapelAdmin} }

	p.Rota("GET /api/workspace/pessoas", plataforma.Acesso{}, a.sectorPeople)

	p.Rota("GET /api/tarefas", acc(modulos.Tarefas), a.listTasks)
	p.Rota("POST /api/tarefas", acc(modulos.Tarefas), a.saveTask)
	p.Rota("GET /api/tarefas/{id}", acc(modulos.Tarefas), a.getTask)
	p.Rota("PUT /api/tarefas/{id}", acc(modulos.Tarefas), a.saveTask)
	p.Rota("POST /api/tarefas/{id}/status", acc(modulos.Tarefas), a.taskStatus)
	p.Rota("DELETE /api/tarefas/{id}", acc(modulos.Tarefas), a.deleteTask)
	p.Rota("POST /api/tarefas/{id}/comentarios", acc(modulos.Tarefas), a.addComment)
	p.Rota("DELETE /api/tarefas/{id}/comentarios/{cid}", acc(modulos.Tarefas), a.deleteComment)

	p.Rota("GET /api/tickets", acc(modulos.Tickets), a.listTickets)
	p.Rota("POST /api/tickets/{id}/resgatar", acc(modulos.Tickets), a.rescueTicket)
	p.Rota("POST /api/tickets/{id}/descartar", acc(modulos.Tickets), a.discardTicket)
	p.Publica("GET /api/publico/setores", a.publicSectors)
	p.Publica("POST /api/publico/tickets", a.publicTicket)
	p.Publica("GET /api/publico/planos", a.publicPlans)
	p.Publica("POST /api/publico/planos", a.publicPlan)

	p.Rota("GET /api/calendario", acc(modulos.Calendario), a.listEvents)
	p.Rota("POST /api/calendario", acc(modulos.Calendario), a.saveEvent)
	p.Rota("PUT /api/calendario/{id}", acc(modulos.Calendario), a.saveEvent)
	p.Rota("DELETE /api/calendario/{id}", acc(modulos.Calendario), a.deleteEvent)

	p.Rota("GET /api/plantao", acc(modulos.Plantao), a.listShifts)
	p.Rota("GET /api/plantao/pessoas", acc(modulos.Plantao), a.shiftPeople)
	p.Rota("GET /api/plantao/feriados", acc(modulos.Plantao), a.holidays)
	p.Rota("POST /api/plantao", adm(modulos.Plantao), a.saveShift)
	p.Rota("POST /api/plantao/rodizio", adm(modulos.Plantao), a.rotation)
	p.Rota("PUT /api/plantao/{id}", adm(modulos.Plantao), a.saveShift)
	p.Rota("DELETE /api/plantao/{id}", adm(modulos.Plantao), a.deleteShift)

	p.Rota("GET /api/tecnicos", acc(modulos.Tecnicos), a.listTechs)
	p.Rota("POST /api/tecnicos", acc(modulos.Tecnicos), a.saveTech)
	p.Rota("PUT /api/tecnicos/{id}", acc(modulos.Tecnicos), a.saveTech)
	p.Rota("POST /api/tecnicos/{id}/entrada", acc(modulos.Tecnicos), a.checkIn)
	p.Rota("POST /api/tecnicos/visitas/{id}/saida", acc(modulos.Tecnicos), a.checkOut)
	p.Rota("PUT /api/tecnicos/visitas/{id}", acc(modulos.Tecnicos), a.editVisit)
	p.Rota("DELETE /api/tecnicos/visitas/{id}", adm(modulos.Tecnicos), a.deleteVisit)
	p.Rota("GET /api/tecnicos/visitas", acc(modulos.Tecnicos), a.listVisits)

	p.Rota("GET /api/avisos", acc(modulos.Avisos), a.listNotices)
	p.Rota("POST /api/avisos", acc(modulos.Avisos), a.saveNotice)
	p.Rota("PUT /api/avisos/{id}", acc(modulos.Avisos), a.saveNotice)
	p.Rota("DELETE /api/avisos/{id}", acc(modulos.Avisos), a.deleteNotice)

	p.Rota("GET /api/links", acc(modulos.Links), a.listLinks)
	p.Rota("POST /api/links", acc(modulos.Links), a.saveLink)
	p.Rota("PUT /api/links/{id}", acc(modulos.Links), a.saveLink)
	p.Rota("DELETE /api/links/{id}", acc(modulos.Links), a.deleteLink)

	p.Rota("GET /api/painel", plataforma.Acesso{}, a.dashboard)
	return a
}

// person é uma pessoa do setor (para escolher responsável e participantes).
type person struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func (a *App) sectorPeople(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `select id, name from users where sector_id=$1 and active and deleted_at is null order by name`, a.P.Setor(r))
	if err != nil {
		web.Internal(w, r, err)
		return
	}
	defer rows.Close()
	list := []person{}
	for rows.Next() {
		var p person
		rows.Scan(&p.ID, &p.Name)
		list = append(list, p)
	}
	web.JSON(w, http.StatusOK, list)
}

// inSector confere se a pessoa é do setor.
func (a *App) inSector(r *http.Request, userID, sectorID int64) bool {
	var ok bool
	a.DB.QueryRow(r.Context(), `select exists(select 1 from users where id=$1 and sector_id=$2 and active and deleted_at is null)`, userID, sectorID).Scan(&ok)
	return ok
}

func parseTime(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil, err
	}
	return &t, nil
}
