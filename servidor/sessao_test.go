package servidor

import (
	"bufio"
	"encoding/json"
	"net"
	"projeto_redes/dominio"
	"projeto_redes/protocolo"
	"strings"
	"testing"
	"time"
)

func enviarRequisicaoTeste(t *testing.T, s *Servidor, req protocolo.Requisicao) protocolo.Resposta {
	t.Helper()
	cliente, servidor := net.Pipe()
	go s.atenderCliente(servidor)
	conteudo, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cliente.Write(append(conteudo, '\n')); err != nil {
		t.Fatal(err)
	}
	linha, err := bufio.NewReader(cliente).ReadString('\n')
	cliente.Close()
	if err != nil {
		t.Fatal(err)
	}
	var resposta protocolo.Resposta
	if err := json.Unmarshal([]byte(strings.TrimSpace(linha)), &resposta); err != nil {
		t.Fatal(err)
	}
	return resposta
}

func TestSessaoAutorizadaEIdentidadeVinculada(t *testing.T) {
	s := &Servidor{}
	token, err := s.criarSessao("passageiro-1")
	if err != nil {
		t.Fatal(err)
	}
	if !s.sessaoValida(token, "passageiro-1") {
		t.Fatal("sessão válida foi rejeitada")
	}
	if s.sessaoValida(token, "passageiro-2") {
		t.Fatal("token foi aceito para outra identidade")
	}
	if requerSessao("CONCLUIR_VIAGEM") == false || requerSessao("LOGIN") || requerSessao("CADASTRAR_USUARIO") {
		t.Fatal("lista de ações que exigem sessão incorreta")
	}
	s.muSessoes.Lock()
	s.sessoes[token] = sessaoUsuario{UsuarioID: "passageiro-1", ExpiraEm: time.Now().Add(-time.Second)}
	s.muSessoes.Unlock()
	if s.sessaoValida(token, "passageiro-1") {
		t.Fatal("sessão expirada foi aceita")
	}
}

func TestAcoesExigemSessaoAutenticada(t *testing.T) {
	s := &Servidor{Gerenciador: dominio.NovoGerenciadorComDiretorio(t.TempDir())}
	cadastro := enviarRequisicaoTeste(t, s, protocolo.Requisicao{TipoAcao: "CADASTRAR_USUARIO", Nome: "Yago", Senha: "senha", Tipo: "passageiro"})
	if !cadastro.Sucesso {
		t.Fatal(cadastro.Mensagem)
	}
	id := cadastro.DadosJSON
	semToken := enviarRequisicaoTeste(t, s, protocolo.Requisicao{TipoAcao: "LISTAR_RESERVAS_PASSAGEIRO", IDUsuario: id})
	if semToken.Sucesso || !strings.Contains(semToken.Mensagem, "Sessão") {
		t.Fatal("ação sem sessão deveria ser negada")
	}
	login := enviarRequisicaoTeste(t, s, protocolo.Requisicao{TipoAcao: "LOGIN", IDUsuario: id, Senha: "senha", TipoUsuario: "passageiro"})
	if !login.Sucesso || login.DadosJSON == "" {
		t.Fatal("login não criou token")
	}
	comToken := enviarRequisicaoTeste(t, s, protocolo.Requisicao{TipoAcao: "LISTAR_RESERVAS_PASSAGEIRO", IDUsuario: id, TokenSessao: login.DadosJSON})
	if !comToken.Sucesso {
		t.Fatalf("ação autenticada foi negada: %s", comToken.Mensagem)
	}
	roubado := enviarRequisicaoTeste(t, s, protocolo.Requisicao{TipoAcao: "LISTAR_RESERVAS_PASSAGEIRO", IDUsuario: "outro_usuario", TokenSessao: login.DadosJSON})
	if roubado.Sucesso {
		t.Fatal("token foi aceito para outra identidade")
	}
}
