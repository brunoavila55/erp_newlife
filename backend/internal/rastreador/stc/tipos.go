package stc

import (
	"encoding/json"
	"errors"
	"time"
)

// Veiculo é um veículo da frota. Bruto guarda o objeto completo do grid: o
// relatório da STC exige esse objeto inteiro e só este pacote o interpreta.
type Veiculo struct {
	ID          int
	Dispositivo string
	Placa       string
	Rotulo      string
	Modelo      string
	Bruto       json.RawMessage
}

// Origem diz de qual chamada da STC veio uma posição.
type Origem string

const (
	OrigemGrid      Origem = "grid"      // última posição lida ao vivo
	OrigemRelatorio Origem = "relatorio" // relatório de posições (carga)
)

// Posicao é um ponto de rastreamento. Campos opcionais são ponteiros: nil
// quando a STC não mandou o valor.
type Posicao struct {
	NSU           int64
	VeiculoID     int
	Em            time.Time // sempre UTC
	Lat, Lon      float64
	VelocidadeKmh *int16
	Direcao       *int16
	Ignicao       *bool
	HodometroKm   *float64
	Tensao        *float64
	Bateria       *string
	Horimetro     *string
	GPSValido     *bool
	Fonte         *string // "Com GPS", "Sem GPS", LBS
	Endereco      *string
	Motorista     *string
	Origem        Origem
	Bruto         json.RawMessage
}

// ErrLimiteRequisicoes: a STC continuou devolvendo 429 mesmo depois das
// esperas. Quem recebe deve parar o ciclo em vez de insistir.
var ErrLimiteRequisicoes = errors.New("stc: limite de requisições (HTTP 429)")
