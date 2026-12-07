package servidor

import (
	"net/http/httptest"
	"projeto_redes/blockchain"
	"projeto_redes/configuracao"
	"projeto_redes/dominio"
	"testing"
)

func montarConsorcioTeste(t *testing.T) (*Servidor, *Servidor, *Servidor, func(), func()) {
	t.Helper()
	pubA, privA, _ := blockchain.GerarParDeChaves()
	pubB, privB, _ := blockchain.GerarParDeChaves()
	pubC, privC, _ := blockchain.GerarParDeChaves()

	dirA, dirB, dirC := t.TempDir(), t.TempDir(), t.TempDir()
	gA := dominio.NovoGerenciadorComDiretorio(dirA)
	gB := dominio.NovoGerenciadorComDiretorio(dirB)
	gC := dominio.NovoGerenciadorComDiretorio(dirC)

	cfgA := configuracao.Configuracao{Empresa: configuracao.Empresa{ID: "empresa_a", Nome: "A", ChavePublica: pubA}, ChavePrivada: privA, DiretorioDados: dirA}
	cfgB := configuracao.Configuracao{Empresa: configuracao.Empresa{ID: "empresa_b", Nome: "B", ChavePublica: pubB}, ChavePrivada: privB, DiretorioDados: dirB}
	cfgC := configuracao.Configuracao{Empresa: configuracao.Empresa{ID: "empresa_c", Nome: "C", ChavePublica: pubC}, ChavePrivada: privC, DiretorioDados: dirC}

	hA := httptest.NewServer(HandlerEmpresaComGerenciador(cfgA.Empresa, gA, cfgA))
	hB := httptest.NewServer(HandlerEmpresaComGerenciador(cfgB.Empresa, gB, cfgB))
	hC := httptest.NewServer(HandlerEmpresaComGerenciador(cfgC.Empresa, gC, cfgC))

	cfgA.Empresa.URL, cfgB.Empresa.URL, cfgC.Empresa.URL = hA.URL, hB.URL, hC.URL
	cfgA.Pares = []configuracao.Empresa{cfgB.Empresa, cfgC.Empresa}
	cfgB.Pares = []configuracao.Empresa{cfgA.Empresa, cfgC.Empresa}
	cfgC.Pares = []configuracao.Empresa{cfgA.Empresa, cfgB.Empresa}

	hA.Config.Handler = HandlerEmpresaComGerenciador(cfgA.Empresa, gA, cfgA)
	hB.Config.Handler = HandlerEmpresaComGerenciador(cfgB.Empresa, gB, cfgB)
	hC.Config.Handler = HandlerEmpresaComGerenciador(cfgC.Empresa, gC, cfgC)

	sA := &Servidor{Gerenciador: gA, Configuracao: &cfgA}
	sB := &Servidor{Gerenciador: gB, Configuracao: &cfgB}
	sC := &Servidor{Gerenciador: gC, Configuracao: &cfgC}
	_ = sA.InicializarBlockchain()
	_ = sB.InicializarBlockchain()
	_ = sC.InicializarBlockchain()

	fechar := func() {
		hA.Close()
		hB.Close()
		hC.Close()
	}
	return sA, sB, sC, fechar, func() { hC.Close() }
}

func TestEtapa2_ReservaEscrowSplitConclusaoEAvaliacao(t *testing.T) {
	sA, sB, sC, fechar, _ := montarConsorcioTeste(t)
	defer fechar()

	// 1. Cadastra Passageiro em A, Motorista 1 em B e Motorista 2 em C
	idPass, _ := sA.Gerenciador.CadastrarUsuario("Rafael", "123", "passageiro")
	idMotB, _ := sB.Gerenciador.CadastrarUsuario("Carlos", "123", "motorista")
	idMotC, _ := sC.Gerenciador.CadastrarUsuario("Ana", "123", "motorista")

	tB := sB.Gerenciador.CadastrarRotaCompleta(idMotB, "10/12/2026", []dominio.ParadaRota{
		{Cidade: "Feira", HorarioSaida: 800, AssentosTotais: 2, Valor: 30.0},
		{Cidade: "Salvador", HorarioSaida: 1000, AssentosTotais: 2, Valor: 0},
	})
	tC := sC.Gerenciador.CadastrarRotaCompleta(idMotC, "10/12/2026", []dominio.ParadaRota{
		{Cidade: "Salvador", HorarioSaida: 1100, AssentosTotais: 2, Valor: 45.0},
		{Cidade: "Aracaju", HorarioSaida: 1500, AssentosTotais: 2, Valor: 0},
	})

	// 2. Passageiro recarrega 100 tokens
	if _, err := sA.RecarregarTokensPassageiro(idPass, 100.0); err != nil {
		t.Fatalf("falha na recarga: %v", err)
	}

	// 3. Reserva itinerário composto (30 + 45 = 75 tokens)
	itens := []dominio.ItemTransacao{
		{EmpresaID: "empresa_b", TrechoID: tB[0], Quantidade: 1},
		{EmpresaID: "empresa_c", TrechoID: tC[0], Quantidade: 1},
	}
	trechos := []dominio.Trecho{
		{ID: tB[0], EmpresaID: "empresa_b", MotoristaID: idMotB, Valor: 30.0, Data: "10/12/2026", HorarioSaida: 800},
		{ID: tC[0], EmpresaID: "empresa_c", MotoristaID: idMotC, Valor: 45.0, Data: "10/12/2026", HorarioSaida: 1100},
	}

	txCoord, err := sA.ExecutarReservaDistribuida(idPass, itens, trechos, 75.0)
	if err != nil {
		t.Fatalf("falha na reserva distribuída com escrow: %v", err)
	}

	// Verifica saldo livre (25) e bloqueado em escrow (75)
	uPass, _ := sA.Gerenciador.ObterUsuario(idPass)
	contaPass, _ := sA.Consenso.Cadeia.ConsultarContaUsuario(uPass.ChavePublica)
	if contaPass.SaldoDisponivel != 25.0 || contaPass.SaldoBloqueado != 75.0 {
		t.Fatalf("escrow incorreto: disp=%.2f bloq=%.2f", contaPass.SaldoDisponivel, contaPass.SaldoBloqueado)
	}

	// 4. Tenta reservar outra viagem de 30 tokens tendo apenas 25 livres -> deve falhar e liberar o hold do assento!
	if _, err := sA.ExecutarReservaDistribuida(idPass, itens, trechos, 30.0); err == nil {
		t.Fatal("deveria bloquear reserva sem saldo livre suficiente")
	}
	trB, _ := sB.Gerenciador.ObterTrecho(tB[0])
	if trB.AssentosPreparados != 0 || trB.AssentosOcupados != 1 {
		t.Fatalf("hold de assento não foi liberado após falha de saldo: %+v", trB)
	}

	// 5. Conclui viagem -> Split atômico (30 para MotB, 45 para MotC)
	if _, err := sA.ConcluirViagemEDistribuirPagamento(idPass, txCoord.ID); err != nil {
		t.Fatalf("falha ao concluir viagem e distribuir pagamento: %v", err)
	}

	// 6. Avalia Motorista B com nota 5 e verifica auditoria a partir da Empresa C
	if _, err := sA.AvaliarUsuarioNaBlockchain(idPass, "empresa_b", idMotB, txCoord.ID, 5); err != nil {
		t.Fatalf("falha ao registrar avaliação: %v", err)
	}

	sC.SincronizarBlockchain()
	uMotB, _ := sB.Gerenciador.ObterUsuario(idMotB)
	uMotC, _ := sC.Gerenciador.ObterUsuario(idMotC)
	contaMotB, _ := sC.Consenso.Cadeia.ConsultarContaUsuario(uMotB.ChavePublica)
	contaMotC, _ := sC.Consenso.Cadeia.ConsultarContaUsuario(uMotC.ChavePublica)

	if contaMotB.SaldoDisponivel != 30.0 || contaMotB.MediaReputacao() != 5.0 {
		t.Fatalf("auditoria em C falhou para Motorista B: %+v", contaMotB)
	}
	if contaMotC.SaldoDisponivel != 45.0 {
		t.Fatalf("auditoria em C falhou para Motorista C: %+v", contaMotC)
	}

	// O usuário pode mudar de empresa sem perder a reputação pública da chave antiga.
	idNovo, err := sC.Gerenciador.CadastrarUsuario("Carlos novo", "123", "motorista")
	if err != nil {
		t.Fatal(err)
	}
	sB.SincronizarBlockchain()
	if _, err := sB.MigrarReputacaoNaBlockchain(idMotB, "empresa_c", idNovo); err != nil {
		t.Fatalf("falha ao vincular a nova identidade: %v", err)
	}
	sC.SincronizarBlockchain()
	uNovo, _ := sC.Gerenciador.ObterUsuario(idNovo)
	contaNova, err := sC.Consenso.Cadeia.ConsultarContaUsuario(uNovo.ChavePublica)
	if err != nil || contaNova.MediaReputacao() != 5.0 || contaNova.TotalAvaliacoes != 1 {
		t.Fatalf("reputação não migrou com o usuário: %+v err=%v", contaNova, err)
	}
}

func TestEtapa2_CancelamentoTardioRetemMultaNaRede(t *testing.T) {
	sA, sB, _, fechar, _ := montarConsorcioTeste(t)
	defer fechar()

	idPass, _ := sA.Gerenciador.CadastrarUsuario("Lucas", "123", "passageiro")
	idMotB, _ := sB.Gerenciador.CadastrarUsuario("Marcos", "123", "motorista")
	tB := sB.Gerenciador.CadastrarRotaCompleta(idMotB, "10/12/2026", []dominio.ParadaRota{
		{Cidade: "A", HorarioSaida: 900, AssentosTotais: 2, Valor: 100.0},
		{Cidade: "B", HorarioSaida: 1000, AssentosTotais: 2, Valor: 0},
	})

	_, _ = sA.RecarregarTokensPassageiro(idPass, 100.0)
	itens := []dominio.ItemTransacao{{EmpresaID: "empresa_b", TrechoID: tB[0], Quantidade: 1}}
	trechos := []dominio.Trecho{{ID: tB[0], EmpresaID: "empresa_b", MotoristaID: idMotB, Valor: 100.0}}

	txCoord, err := sA.ExecutarReservaDistribuida(idPass, itens, trechos, 100.0)
	if err != nil {
		t.Fatal(err)
	}

	// Executa cancelamento tardio (20% retido para motorista, 80% devolvido ao passageiro)
	res, _ := sA.Gerenciador.ObterReserva(txCoord.ID)
	if err := sA.ProcessarCancelamentoNaBlockchain(res, false, true); err != nil {
		t.Fatalf("falha no cancelamento tardio: %v", err)
	}

	_ = sB.Consenso.Cadeia.CarregarDoDisco()
	uPass, _ := sA.Gerenciador.ObterUsuario(idPass)
	uMotB, _ := sB.Gerenciador.ObterUsuario(idMotB)
	contaPass, _ := sA.Consenso.Cadeia.ConsultarContaUsuario(uPass.ChavePublica)
	contaMotB, _ := sB.Consenso.Cadeia.ConsultarContaUsuario(uMotB.ChavePublica)

	if contaPass.SaldoDisponivel != 80.0 || contaPass.SaldoBloqueado != 0.0 {
		t.Fatalf("estorno parcial incorreto: %+v", contaPass)
	}
	if contaMotB.SaldoDisponivel != 20.0 {
		t.Fatalf("motorista deveria receber 20.0 de multa, recebeu %.2f", contaMotB.SaldoDisponivel)
	}
}

func TestConsensoContinuaComUmNoIndisponivel(t *testing.T) {
	sA, _, _, fechar, pararC := montarConsorcioTeste(t)
	defer fechar()
	pararC()

	idPassageiro, err := sA.Gerenciador.CadastrarUsuario("Teste", "123", "passageiro")
	if err != nil {
		t.Fatal(err)
	}
	bloco, err := sA.RecarregarTokensPassageiro(idPassageiro, 25)
	if err != nil {
		t.Fatalf("a maioria online deveria confirmar a recarga: %v", err)
	}
	if bloco.Indice != 1 || len(bloco.AssinaturasValidadores) < 2 {
		t.Fatalf("bloco sem maioria de assinaturas: %+v", bloco)
	}
}
