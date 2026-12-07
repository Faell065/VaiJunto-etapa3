package blockchain

import (
	"testing"
	"time"
)

func TestLedgerRejeitaRecargaDeEmissorNaoAutorizado(t *testing.T) {
	pubEmissor, _, _ := GerarParDeChaves()
	pubAtacante, privAtacante, _ := GerarParDeChaves()
	pubDestino, _, _ := GerarParDeChaves()
	bc := &Blockchain{}
	bc.DefinirEmissoresAutorizados(map[string]string{"empresa_a": pubEmissor})
	tx := Transacao{ID: "recarga-forjada", Tipo: TxRecarga, Remetente: pubAtacante, Destinatario: pubDestino, Valor: 10}
	if err := AssinarTransacao(&tx, privAtacante); err != nil {
		t.Fatal(err)
	}
	if err := bc.ValidarTransacoesParaNovoBloco([]Transacao{tx}); err == nil {
		t.Fatal("recarga assinada por usuário comum foi aceita")
	}
}

func TestEscrowVinculaProprietarioEImpedeReplay(t *testing.T) {
	e := novoEstadoConsorcio()
	passageiro, _, _ := GerarParDeChaves()
	motorista, _, _ := GerarParDeChaves()
	atacante, _, _ := GerarParDeChaves()
	empresa, _, _ := GerarParDeChaves()
	if err := e.aplicarTransacaoNoEstado(Transacao{ID: "recarga", Tipo: TxRecarga, Remetente: "empresa", Destinatario: passageiro, Valor: 100}); err != nil {
		t.Fatal(err)
	}
	if err := e.aplicarTransacaoNoEstado(Transacao{ID: "reserva", Tipo: TxReservaEscrow, Remetente: passageiro, Valor: 60, ReferenciaID: "res-1", Participantes: []string{passageiro, motorista, empresa}, PartidasMotorista: map[string]int64{motorista: time.Now().Add(-time.Hour).Unix()}}); err != nil {
		t.Fatal(err)
	}
	fraude := Transacao{ID: "fraude", Tipo: TxLiberarPagamento, Remetente: atacante, Destinatario: atacante, Valor: 10, ReferenciaID: "res-1"}
	if err := e.aplicarTransacaoNoEstado(fraude); err == nil {
		t.Fatal("outro participante conseguiu gastar o escrow")
	}
	pagamento := Transacao{ID: "pagamento", Tipo: TxLiberarPagamento, Remetente: passageiro, Destinatario: motorista, Valor: 60, ReferenciaID: "res-1"}
	if err := e.aplicarTransacaoNoEstado(pagamento); err != nil {
		t.Fatal(err)
	}
	if err := e.aplicarTransacaoNoEstado(pagamento); err == nil {
		t.Fatal("replay de transação foi aceito")
	}
	if e.Contas[motorista].SaldoDisponivel != 60 || e.Contas[passageiro].SaldoBloqueado != 0 {
		t.Fatalf("saldos após liquidação inesperados: motorista=%+v passageiro=%+v", e.Contas[motorista], e.Contas[passageiro])
	}
}

func TestOcorrenciaDeAusenciaDependeDoHorarioRegistrado(t *testing.T) {
	e := novoEstadoConsorcio()
	passageiro, _, _ := GerarParDeChaves()
	motorista, _, _ := GerarParDeChaves()
	partida := time.Now().Add(time.Hour).Unix()
	if err := e.aplicarTransacaoNoEstado(Transacao{ID: "rec", Tipo: TxRecarga, Destinatario: passageiro, Valor: 10}); err != nil {
		t.Fatal(err)
	}
	if err := e.aplicarTransacaoNoEstado(Transacao{ID: "esc", Tipo: TxReservaEscrow, Remetente: passageiro, Valor: 10, ReferenciaID: "viagem", Participantes: []string{passageiro, motorista}, PartidasMotorista: map[string]int64{motorista: partida}}); err != nil {
		t.Fatal(err)
	}
	ocorrencia := Transacao{ID: "ausencia", Tipo: TxOcorrencia, Timestamp: partida - 1, Remetente: passageiro, Destinatario: motorista, Evento: "AUSENCIA", ReferenciaID: "viagem"}
	if err := e.aplicarTransacaoNoEstado(ocorrencia); err == nil {
		t.Fatal("ausência antes da partida foi aceita")
	}
	ocorrencia.Timestamp = partida
	if err := e.aplicarTransacaoNoEstado(ocorrencia); err != nil {
		t.Fatalf("ausência após partida deveria ser aceita: %v", err)
	}
	if err := e.aplicarTransacaoNoEstado(ocorrencia); err == nil {
		t.Fatal("ocorrência duplicada foi aceita")
	}
}
