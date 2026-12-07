package servidor

import (
	"net/http/httptest"
	"projeto_redes/blockchain"
	"projeto_redes/configuracao"
	"projeto_redes/dominio"
	"testing"
	"time"
)

func TestConsensoDistribuidoQuorumESincronizacaoHTTP(t *testing.T) {
	pubA, privA, _ := blockchain.GerarParDeChaves()
	pubB, privB, _ := blockchain.GerarParDeChaves()
	pubC, privC, _ := blockchain.GerarParDeChaves()

	dirA, dirB, dirC := t.TempDir(), t.TempDir(), t.TempDir()
	gA := dominio.NovoGerenciadorComDiretorio(dirA)
	gB := dominio.NovoGerenciadorComDiretorio(dirB)
	gC := dominio.NovoGerenciadorComDiretorio(dirC)

	// Cria configurações base (URLs serão preenchidas após subir os httptest servers)
	cfgA := configuracao.Configuracao{
		Empresa:      configuracao.Empresa{ID: "empresa_a", Nome: "A", ChavePublica: pubA},
		ChavePrivada: privA, DiretorioDados: dirA,
	}
	cfgB := configuracao.Configuracao{
		Empresa:      configuracao.Empresa{ID: "empresa_b", Nome: "B", ChavePublica: pubB},
		ChavePrivada: privB, DiretorioDados: dirB,
	}
	cfgC := configuracao.Configuracao{
		Empresa:      configuracao.Empresa{ID: "empresa_c", Nome: "C", ChavePublica: pubC},
		ChavePrivada: privC, DiretorioDados: dirC,
	}

	srvHTTP_A := httptest.NewServer(HandlerEmpresaComGerenciador(cfgA.Empresa, gA, cfgA))
	defer srvHTTP_A.Close()
	srvHTTP_B := httptest.NewServer(HandlerEmpresaComGerenciador(cfgB.Empresa, gB, cfgB))
	defer srvHTTP_B.Close()
	srvHTTP_C := httptest.NewServer(HandlerEmpresaComGerenciador(cfgC.Empresa, gC, cfgC))
	defer srvHTTP_C.Close()

	cfgA.Empresa.URL = srvHTTP_A.URL
	cfgB.Empresa.URL = srvHTTP_B.URL
	cfgC.Empresa.URL = srvHTTP_C.URL

	cfgA.Pares = []configuracao.Empresa{cfgB.Empresa, cfgC.Empresa}
	cfgB.Pares = []configuracao.Empresa{cfgA.Empresa, cfgC.Empresa}
	cfgC.Pares = []configuracao.Empresa{cfgA.Empresa, cfgB.Empresa}

	// Atualiza os handlers com os pares configurados
	srvHTTP_A.Config.Handler = HandlerEmpresaComGerenciador(cfgA.Empresa, gA, cfgA)
	srvHTTP_B.Config.Handler = HandlerEmpresaComGerenciador(cfgB.Empresa, gB, cfgB)
	srvHTTP_C.Config.Handler = HandlerEmpresaComGerenciador(cfgC.Empresa, gC, cfgC)

	sA := &Servidor{Gerenciador: gA, Configuracao: &cfgA}
	_ = sA.InicializarBlockchain()

	// 1. Cadastra um passageiro na Empresa A e gera uma recarga de 80 tokens
	idPass, err := gA.CadastrarUsuario("Rafael", "123", "passageiro")
	if err != nil {
		t.Fatal(err)
	}
	usuarioPass, _ := gA.ObterUsuario(idPass)

	tx := blockchain.Transacao{
		ID:           "tx_recarga_rede_1",
		Tipo:         blockchain.TxRecarga,
		Timestamp:    time.Now().Unix(),
		Remetente:    pubA,
		Destinatario: usuarioPass.ChavePublica,
		Valor:        80.0,
	}
	_ = blockchain.AssinarTransacao(&tx, privA)

	// 2. Derruba o servidor C antes da proposta para testar Quórum (2 de 3)
	srvHTTP_C.Close()

	blocoSelado, err := sA.ProporBlocoConsorcio([]blockchain.Transacao{tx})
	if err != nil {
		t.Fatalf("consenso deveria funcionar com 2 de 3 nós ativos: %v", err)
	}
	if len(blocoSelado.AssinaturasValidadores) != 2 {
		t.Fatalf("esperados 2 votos válidos, obtidos %d", len(blocoSelado.AssinaturasValidadores))
	}

	// 3. Verifica se a Empresa B recebeu e gravou o bloco automaticamente no disco
	sB := &Servidor{Gerenciador: gB, Configuracao: &cfgB}
	_ = sB.InicializarBlockchain()
	contaNoB, err := sB.Consenso.Cadeia.ConsultarContaUsuario(usuarioPass.ChavePublica)
	if err != nil || contaNoB.SaldoDisponivel != 80.0 {
		t.Fatalf("Empresa B não sincronizou o saldo: %+v err=%v", contaNoB, err)
	}

	// 4. Simula o servidor C voltando ao ar e sincronizando a cadeia perdida
	sC := &Servidor{Gerenciador: gC, Configuracao: &cfgC}
	_ = sC.InicializarBlockchain()
	sC.SincronizarBlockchain()

	contaNoC, err := sC.Consenso.Cadeia.ConsultarContaUsuario(usuarioPass.ChavePublica)
	if err != nil || contaNoC.SaldoDisponivel != 80.0 {
		t.Fatalf("Empresa C não recuperou o histórico ao religar: %+v err=%v", contaNoC, err)
	}
}
