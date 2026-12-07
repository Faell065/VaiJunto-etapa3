package servidor

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"projeto_redes/blockchain"
	"strings"
	"time"
)

// RequisicaoPropostaBloco trafega na Fase 1 do consenso (pedido de voto aos pares).
type RequisicaoPropostaBloco struct {
	Bloco blockchain.Bloco `json:"bloco"`
}

// RespostaVotoBloco carrega a aprovação assinada de um nó validador.
type RespostaVotoBloco struct {
	Aprovado   bool   `json:"aprovado"`
	EmpresaID  string `json:"empresa_id"`
	Assinatura string `json:"assinatura,omitempty"`
	Motivo     string `json:"motivo,omitempty"`
}

// InicializarBlockchain instancia o Ledger local e configura as chaves dos validadores.
func (s *Servidor) InicializarBlockchain() error {
	if s.Configuracao == nil {
		return fmt.Errorf("configuração ausente")
	}
	if len(s.Configuracao.Pares) < 2 {
		return fmt.Errorf("consórcio exige ao menos três nós configurados")
	}
	caminhoLedger := filepath.Join(s.Configuracao.DiretorioDados, "ledger.json")
	bc, err := blockchain.NovaBlockchain(caminhoLedger)
	if err != nil {
		return err
	}

	priv := s.Configuracao.ChavePrivada
	pub := s.Configuracao.Empresa.ChavePublica
	pubDerivada, err := blockchain.ChavePublicaDaPrivada(priv)
	if err != nil || pub == "" || pubDerivada != pub {
		return fmt.Errorf("chaves estáveis da empresa ausentes ou incompatíveis")
	}

	chaves := make(map[string]string)
	chaves[s.Configuracao.Empresa.ID] = pub
	for _, par := range s.Configuracao.Pares {
		if par.ChavePublica == "" || par.ID == s.Configuracao.Empresa.ID {
			return fmt.Errorf("chave pública Ed25519 ausente para o nó %s", par.ID)
		}
		chaves[par.ID] = par.ChavePublica
	}

	totalNos := len(chaves)
	quorum := (totalNos / 2) + 1
	bc.DefinirEmissoresAutorizados(chaves)

	s.Consenso = &blockchain.GerenciadorConsenso{
		EmpresaID:      s.Configuracao.Empresa.ID,
		ChavePrivada:   priv,
		ChavesEmpresas: chaves,
		QuorumMinimo:   quorum,
		Cadeia:         bc,
	}
	return nil
}

// ProporBlocoConsorcio cria um bloco com as transações, coleta votos assinados dos pares
// e anexa o bloco na cadeia se o quórum mínimo for atingido.
func (s *Servidor) ProporBlocoConsorcio(transacoes []blockchain.Transacao) (blockchain.Bloco, error) {
	if s.Consenso == nil {
		return blockchain.Bloco{}, fmt.Errorf("blockchain não inicializada")
	}
	if err := blockchain.ValidarCadeiaCompleta(s.Consenso.Cadeia.ObterTodosBlocos(), s.Consenso.ChavesEmpresas, s.Consenso.QuorumMinimo); err != nil {
		return blockchain.Bloco{}, fmt.Errorf("cadeia local não íntegra: %w", err)
	}

	s.muConsenso.Lock()
	defer s.muConsenso.Unlock()

	// 1. Valida localmente antes de incomodar a rede
	if err := s.Consenso.Cadeia.ValidarTransacoesParaNovoBloco(transacoes); err != nil {
		return blockchain.Bloco{}, err
	}

	ultimo := s.Consenso.Cadeia.ObterUltimoBloco()
	novoBloco := blockchain.Bloco{
		Indice:                 ultimo.Indice + 1,
		Timestamp:              time.Now().Unix(),
		Transacoes:             transacoes,
		HashAnterior:           ultimo.HashAtual,
		ProponenteID:           s.Consenso.EmpresaID,
		AssinaturasValidadores: make(map[string]string),
	}

	hash, err := blockchain.CalcularHashBloco(novoBloco)
	if err != nil {
		return blockchain.Bloco{}, err
	}
	novoBloco.HashAtual = hash

	// 2. O próprio proponente assina o hash do bloco (Voto #1)
	assinaturaPropria, err := blockchain.AssinarHashBloco(novoBloco.HashAtual, s.Consenso.ChavePrivada)
	if err != nil {
		return blockchain.Bloco{}, err
	}
	novoBloco.AssinaturasValidadores[s.Consenso.EmpresaID] = assinaturaPropria

	// 3. Solicita votos aos pares via API REST
	cliente := NovoClienteREST(s.Configuracao.Empresa.ID, s.Configuracao.ChaveHMAC, 1500*time.Millisecond)
	for _, par := range s.Configuracao.Pares {
		status, body, err := cliente.ChamarComRepeticao(
			http.MethodPost,
			strings.TrimRight(par.URL, "/")+"/api/v1/blocos/propor",
			"prop-"+novoBloco.HashAtual+"-"+par.ID,
			RequisicaoPropostaBloco{Bloco: novoBloco},
			2,
		)
		if err != nil || status != http.StatusOK {
			continue // Par offline ou recusou; segue tentando os demais para fechar quórum
		}

		var voto RespostaVotoBloco
		if err := json.Unmarshal(body, &voto); err == nil && voto.Aprovado {
			if pubPar, ok := s.Consenso.ChavesEmpresas[par.ID]; ok {
				if blockchain.VerificarAssinaturaBloco(novoBloco.HashAtual, pubPar, voto.Assinatura) {
					novoBloco.AssinaturasValidadores[par.ID] = voto.Assinatura
				}
			}
		}
	}

	// 4. Verifica se atingiu o Quórum (maioria simples)
	if len(novoBloco.AssinaturasValidadores) < s.Consenso.QuorumMinimo {
		return blockchain.Bloco{}, fmt.Errorf("quórum insuficiente para selar bloco: %d/%d votos",
			len(novoBloco.AssinaturasValidadores), s.Consenso.QuorumMinimo)
	}

	// 5. Persiste localmente e propaga o bloco selado para os pares anexarem
	if err := s.Consenso.Cadeia.AdicionarBloco(novoBloco, s.Consenso.ChavesEmpresas, s.Consenso.QuorumMinimo); err != nil {
		return blockchain.Bloco{}, err
	}

	for _, par := range s.Configuracao.Pares {
		_, _, _ = cliente.ChamarComRepeticao(
			http.MethodPost,
			strings.TrimRight(par.URL, "/")+"/api/v1/blocos/confirmar",
			"conf-"+novoBloco.HashAtual+"-"+par.ID,
			novoBloco,
			2,
		)
	}

	return novoBloco, nil
}

// SincronizarBlockchain consulta os pares online, valida a cadeia mais longa recebida
// e substitui a cópia local caso esteja desatualizada ou tenha sido adulterada.
func (s *Servidor) SincronizarBlockchain() {
	if s.Consenso == nil || s.Configuracao == nil {
		return
	}

	// Verifica primeiro se a própria cadeia local sofreu adulteração em disco
	cadeiaLocal := s.Consenso.Cadeia.ObterTodosBlocos()
	localCorrompida := blockchain.ValidarCadeiaCompleta(cadeiaLocal, s.Consenso.ChavesEmpresas, s.Consenso.QuorumMinimo) != nil

	cliente := NovoClienteREST(s.Configuracao.Empresa.ID, s.Configuracao.ChaveHMAC, 1500*time.Millisecond)
	for _, par := range s.Configuracao.Pares {
		status, body, err := cliente.Chamar(
			http.MethodGet,
			strings.TrimRight(par.URL, "/")+"/api/v1/blocos/cadeia",
			"sync-"+par.ID,
			nil,
		)
		if err != nil || status != http.StatusOK {
			continue
		}

		var cadeiaRemota []blockchain.Bloco
		if err := json.Unmarshal(body, &cadeiaRemota); err != nil {
			continue
		}

		if err := blockchain.ValidarCadeiaCompleta(cadeiaRemota, s.Consenso.ChavesEmpresas, s.Consenso.QuorumMinimo); err != nil {
			fmt.Printf("[AUDITORIA] Cadeia recebida de %s rejeitada por fraude/inconsistência: %v\n", par.ID, err)
			continue
		}

		if localCorrompida || len(cadeiaRemota) > len(cadeiaLocal) {
			if localCorrompida {
				// Reseta localmente para permitir a substituição pela cadeia íntegra
				s.Consenso.Cadeia.Blocos = s.Consenso.Cadeia.Blocos[:1]
			}
			if err := s.Consenso.Cadeia.SubstituirCadeiaSeValida(cadeiaRemota, s.Consenso.ChavesEmpresas, s.Consenso.QuorumMinimo); err == nil {
				fmt.Printf("[BLOCKCHAIN] Cadeia sincronizada com sucesso a partir de %s (%d blocos)\n", par.ID, len(cadeiaRemota))
				cadeiaLocal = s.Consenso.Cadeia.ObterTodosBlocos()
				localCorrompida = false
			}
		}
	}
}
