package blockchain

import (
	"path/filepath"
	"testing"
	"time"
)

// Helper para criar um bloco válido assinado pelo quórum de empresas do consórcio
func criarBlocoAssinado(t *testing.T, bc *Blockchain, proponente string, txs []Transacao, privKeys map[string]string) Bloco {
	t.Helper()

	if err := bc.ValidarTransacoesParaNovoBloco(txs); err != nil {
		t.Fatalf("transações inválidas para o bloco: %v", err)
	}

	ultimo := bc.ObterUltimoBloco()
	novo := Bloco{
		Indice:                 ultimo.Indice + 1,
		Timestamp:              time.Now().Unix(),
		Transacoes:             txs,
		HashAnterior:           ultimo.HashAtual,
		ProponenteID:           proponente,
		AssinaturasValidadores: make(map[string]string),
	}

	hash, err := CalcularHashBloco(novo)
	if err != nil {
		t.Fatalf("erro ao calcular hash: %v", err)
	}
	novo.HashAtual = hash

	// Simula os validadores do consórcio assinando o bloco aprovado
	for empID, priv := range privKeys {
		sig, err := AssinarHashBloco(novo.HashAtual, priv)
		if err != nil {
			t.Fatalf("erro ao assinar bloco pela %s: %v", empID, err)
		}
		novo.AssinaturasValidadores[empID] = sig
	}

	return novo
}

func TestFluxoFinanceiroEscrowSplitEGastoDuplo(t *testing.T) {
	dir := t.TempDir()
	bc, err := NovaBlockchain(filepath.Join(dir, "ledger_a.json"))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Gera identidades Ed25519 para 3 empresas, 1 passageiro e 2 motoristas
	pubEmpA, privEmpA, _ := GerarParDeChaves()
	pubEmpB, privEmpB, _ := GerarParDeChaves()
	pubEmpC, _, _ := GerarParDeChaves()

	chavesPublicasEmpresas := map[string]string{
		"empresa_a": pubEmpA,
		"empresa_b": pubEmpB,
		"empresa_c": pubEmpC,
	}
	// Quórum de 2 votos (empresa_a e empresa_b assinam; empresa_c simula estar offline)
	validadoresOnline := map[string]string{
		"empresa_a": privEmpA,
		"empresa_b": privEmpB,
	}
	quorum := 2

	pubPass, privPass, _ := GerarParDeChaves()
	pubMot1, privMot1, _ := GerarParDeChaves()
	pubMot2, _, _ := GerarParDeChaves()

	// 2. Bloco 1: Passageiro deposita 100 tokens (Recarga)
	txRecarga := Transacao{
		ID:           "tx_rec_1",
		Tipo:         TxRecarga,
		Timestamp:    time.Now().Unix(),
		Remetente:    pubEmpA, // Empresa A emite a recarga
		Destinatario: pubPass,
		Valor:        100.0,
	}
	_ = AssinarTransacao(&txRecarga, privEmpA)

	bloco1 := criarBlocoAssinado(t, bc, "empresa_a", []Transacao{txRecarga}, validadoresOnline)
	if err := bc.AdicionarBloco(bloco1, chavesPublicasEmpresas, quorum); err != nil {
		t.Fatalf("falha ao adicionar bloco 1: %v", err)
	}

	// 3. Bloco 2: Passageiro reserva itinerário multi-empresa de 60 tokens (Escrow)
	txReserva := Transacao{
		ID:                "tx_res_1",
		Tipo:              TxReservaEscrow,
		Timestamp:         time.Now().Unix(),
		Remetente:         pubPass,
		Destinatario:      pubEmpA,
		Valor:             60.0,
		ReferenciaID:      "itin_001",
		Participantes:     []string{pubPass, pubMot1, pubMot2},
		PartidasMotorista: map[string]int64{pubMot1: time.Now().Add(time.Hour).Unix(), pubMot2: time.Now().Add(time.Hour).Unix()},
	}
	_ = AssinarTransacao(&txReserva, privPass)

	bloco2 := criarBlocoAssinado(t, bc, "empresa_a", []Transacao{txReserva}, validadoresOnline)
	if err := bc.AdicionarBloco(bloco2, chavesPublicasEmpresas, quorum); err != nil {
		t.Fatalf("falha ao adicionar bloco 2: %v", err)
	}

	contaPass, _ := bc.ConsultarContaUsuario(pubPass)
	if contaPass.SaldoDisponivel != 40.0 || contaPass.SaldoBloqueado != 60.0 {
		t.Fatalf("saldo incorreto após escrow: disp=%.2f bloq=%.2f", contaPass.SaldoDisponivel, contaPass.SaldoBloqueado)
	}

	// 4. Teste de Gasto Duplo: Passageiro tenta reservar outra carona de 50 tokens tendo só 40 livres
	txGastoDuplo := Transacao{
		ID:                "tx_res_fraude",
		Tipo:              TxReservaEscrow,
		Timestamp:         time.Now().Unix(),
		Remetente:         pubPass,
		Destinatario:      pubEmpB,
		Valor:             50.0,
		ReferenciaID:      "itin_002",
		Participantes:     []string{pubPass, pubMot1},
		PartidasMotorista: map[string]int64{pubMot1: time.Now().Add(time.Hour).Unix()},
	}
	_ = AssinarTransacao(&txGastoDuplo, privPass)

	if err := bc.ValidarTransacoesParaNovoBloco([]Transacao{txGastoDuplo}); err == nil {
		t.Fatal("ERRO: o sistema permitiu gasto duplo!")
	}

	// 5. Bloco 3: Viagem concluída -> Split de pagamento atômico (35 para Mot1, 25 para Mot2) + Avaliação
	txSplit1 := Transacao{
		ID: "tx_pay_1", Tipo: TxLiberarPagamento, Timestamp: time.Now().Unix(),
		Remetente: pubPass, Destinatario: pubMot1, Valor: 35.0, ReferenciaID: "itin_001",
	}
	txSplit2 := Transacao{
		ID: "tx_pay_2", Tipo: TxLiberarPagamento, Timestamp: time.Now().Unix(),
		Remetente: pubPass, Destinatario: pubMot2, Valor: 25.0, ReferenciaID: "itin_001",
	}
	txNota := Transacao{
		ID: "tx_rate_1", Tipo: TxAvaliacao, Timestamp: time.Now().Unix(),
		Remetente: pubPass, Destinatario: pubMot1, Nota: 4, ReferenciaID: "itin_001",
	}
	_ = AssinarTransacao(&txSplit1, privPass)
	_ = AssinarTransacao(&txSplit2, privPass)
	_ = AssinarTransacao(&txNota, privPass)

	bloco3 := criarBlocoAssinado(t, bc, "empresa_a", []Transacao{txSplit1, txSplit2, txNota}, validadoresOnline)
	if err := bc.AdicionarBloco(bloco3, chavesPublicasEmpresas, quorum); err != nil {
		t.Fatalf("falha ao adicionar bloco 3: %v", err)
	}

	// Verifica saldos finais e reputação
	contaPass, _ = bc.ConsultarContaUsuario(pubPass)
	contaMot1, _ := bc.ConsultarContaUsuario(pubMot1)
	contaMot2, _ := bc.ConsultarContaUsuario(pubMot2)

	if contaPass.SaldoDisponivel != 40.0 || contaPass.SaldoBloqueado != 0.0 {
		t.Fatalf("saldo final do passageiro incorreto: %+v", contaPass)
	}
	if contaMot1.SaldoDisponivel != 35.0 || contaMot1.MediaReputacao() != 4.0 {
		t.Fatalf("conta do motorista 1 incorreta: %+v", contaMot1)
	}
	if contaMot2.SaldoDisponivel != 25.0 {
		t.Fatalf("conta do motorista 2 incorreta: %+v", contaMot2)
	}

	// A reputação acompanha a identidade quando o usuário migra para outra empresa.
	pubMot1Nova, _, _ := GerarParDeChaves()
	txMigracao := Transacao{ID: "tx_migracao_motorista", Tipo: TxMigracaoIdentidade, Timestamp: time.Now().Unix(), Remetente: pubMot1, Destinatario: pubMot1Nova, ReferenciaID: "migracao-mot1"}
	if err := AssinarTransacao(&txMigracao, privMot1); err != nil {
		t.Fatal(err)
	}
	bloco4 := criarBlocoAssinado(t, bc, "empresa_a", []Transacao{txMigracao}, validadoresOnline)
	if err := bc.AdicionarBloco(bloco4, chavesPublicasEmpresas, quorum); err != nil {
		t.Fatalf("falha ao registrar migração: %v", err)
	}
	contaMigrada, err := bc.ConsultarContaUsuario(pubMot1Nova)
	if err != nil || contaMigrada.MediaReputacao() != 4.0 || contaMigrada.TotalAvaliacoes != 1 {
		t.Fatalf("reputação não acompanhou a nova identidade: %+v err=%v", contaMigrada, err)
	}
}

func TestDeteccaoAdulteracaoERecuperacaoPorMaioria(t *testing.T) {
	dir := t.TempDir()
	bcA, _ := NovaBlockchain(filepath.Join(dir, "ledger_a.json"))
	bcB, _ := NovaBlockchain(filepath.Join(dir, "ledger_b.json"))

	pubEmpA, privEmpA, _ := GerarParDeChaves()
	pubEmpB, privEmpB, _ := GerarParDeChaves()
	pubPass, _, _ := GerarParDeChaves()

	chaves := map[string]string{"empresa_a": pubEmpA, "empresa_b": pubEmpB}
	privs := map[string]string{"empresa_a": privEmpA, "empresa_b": privEmpB}

	tx := Transacao{
		ID: "tx_1", Tipo: TxRecarga, Timestamp: time.Now().Unix(),
		Remetente: pubEmpA, Destinatario: pubPass, Valor: 50.0,
	}
	_ = AssinarTransacao(&tx, privEmpA)

	bloco1 := criarBlocoAssinado(t, bcA, "empresa_a", []Transacao{tx}, privs)
	_ = bcA.AdicionarBloco(bloco1, chaves, 2)
	_ = bcB.AdicionarBloco(bloco1, chaves, 2)

	// SIMULAÇÃO DA ARGUIÇÃO: Empresa A adultera manualmente o valor de 50 para 5000 no seu histórico
	bcA.Blocos[1].Transacoes[0].Valor = 5000.0

	// 1. Auditoria detecta a adulteração imediatamente
	if err := ValidarCadeiaCompleta(bcA.ObterTodosBlocos(), chaves, 2); err == nil {
		t.Fatal("ERRO: cadeia adulterada não foi detectada!")
	}

	// 2. Mesmo se o invasor recalcular o SHA-256 do bloco adulterado, a assinatura Ed25519 barra a fraude
	hashFalso, _ := CalcularHashBloco(bcA.Blocos[1])
	bcA.Blocos[1].HashAtual = hashFalso
	if err := ValidarCadeiaCompleta(bcA.ObterTodosBlocos(), chaves, 2); err == nil {
		t.Fatal("ERRO: assinatura Ed25519 deveria rejeitar o hash falsificado!")
	}

	// 3. Empresa A descarta a cópia corrompida e se recupera sincronizando com a cadeia íntegra de B
	bcA.Blocos = bcA.Blocos[:1] // Reseta para o Gênesis
	if err := bcA.SubstituirCadeiaSeValida(bcB.ObterTodosBlocos(), chaves, 2); err != nil {
		t.Fatalf("falha ao recuperar cadeia íntegra de B: %v", err)
	}

	contaRecuperada, _ := bcA.ConsultarContaUsuario(pubPass)
	if contaRecuperada.SaldoDisponivel != 50.0 {
		t.Fatalf("saldo recuperado deveria ser 50.0, obtido %.2f", contaRecuperada.SaldoDisponivel)
	}
}
