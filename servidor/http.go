package servidor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"projeto_redes/configuracao"
	"projeto_redes/dominio"
	"strings"
	"time"

	"projeto_redes/blockchain"
)

type RequisicaoBuscaRest struct {
	Origem  string `json:"origem"`
	Destino string `json:"destino"`
	Data    string `json:"data"`
}

type RespostaErroRest struct {
	Erro string `json:"erro"`
}

type TrechoRest struct {
	Recurso             string  `json:"recurso"`
	EmpresaID           string  `json:"empresa_id"`
	TrechoID            string  `json:"trecho_id"`
	RotaID              string  `json:"rota_id"`
	MotoristaID         string  `json:"motorista_id"`
	Origem              string  `json:"origem"`
	Destino             string  `json:"destino"`
	Data                string  `json:"data"`
	HorarioSaida        int     `json:"horario_saida"`
	HorarioChegada      int     `json:"horario_chegada"`
	AssentosDisponiveis int     `json:"assentos_disponiveis"`
	Valor               float64 `json:"valor"`
}

type ItinerarioRest struct {
	ID                  string       `json:"id"`
	Trechos             []TrechoRest `json:"trechos"`
	ValorTotal          float64      `json:"valor_total"`
	AssentosDisponiveis int          `json:"assentos_disponiveis"`
}

type RespostaBuscaRest struct {
	EmpresaID   string           `json:"empresa_id"`
	Itinerarios []ItinerarioRest `json:"itinerarios"`
}

type DecisaoTransacaoRest struct {
	ID      string `json:"tx_id"`
	Motivo  string `json:"motivo,omitempty"`
	Lamport uint64 `json:"lamport,omitempty"`
}

// NovoServidorConfigurado é o "cérebro" de inicialização. Restaura dados,
// liga os daemons de fundo (Background goroutines) e varre lixos residuais.
func NovoServidorConfigurado(c configuracao.Configuracao) *Servidor {
	servidor := &Servidor{
		Gerenciador:  dominio.NovoGerenciadorComDiretorio(c.DiretorioDados),
		Configuracao: &c,
	}
	if err := servidor.InicializarBlockchain(); err != nil {
		servidor.erroInicializacao = err
		return servidor
	}
	for _, tx := range servidor.Gerenciador.TransacoesQuePrecisamRecuperacao() {
		fmt.Printf("[RECUPERAÇÃO] Transação local aguarda decisão: %s estado=%s\n", tx.ID, tx.Estado)
	}
	for _, tx := range servidor.Gerenciador.TransacoesCoordenadorasParaRetomar() {
		fmt.Printf("[RECUPERAÇÃO] Transação coordenadora deve ser retomada: %s estado=%s\n", tx.ID, tx.Estado)
	}

	// Goroutine de Recuperação de Estado pós-crash
	go servidor.RecuperarTransacoes()
	go servidor.SincronizarBlockchain()

	// Goroutine de limpeza periódica de transações preparadas expiradas (TTL 3 minutos).
	// Soluciona o vazamento de vagas em caso de isolamento de rede do Participante.
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			servidor.Gerenciador.LimparTransacoesExpiradas(180)
		}
	}()

	return servidor
}

func escreverJSON(w http.ResponseWriter, status int, valor interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(valor)
}

func rejeitarMetodo(w http.ResponseWriter, metodos ...string) {
	w.Header().Set("Allow", strings.Join(metodos, ", "))
	escreverJSON(w, http.StatusMethodNotAllowed, RespostaErroRest{Erro: "método não permitido"})
}

func trechoRest(e configuracao.Empresa, t dominio.Trecho) TrechoRest {
	return TrechoRest{
		Recurso: fmt.Sprintf("%s/%s", e.ID, t.ID), EmpresaID: e.ID,
		TrechoID: t.ID, RotaID: t.RotaID, MotoristaID: t.MotoristaID,
		Origem: t.Origem, Destino: t.Destino, Data: t.Data,
		HorarioSaida: t.HorarioSaida, HorarioChegada: t.HorarioChegada,
		AssentosDisponiveis: t.AssentosTotais - t.AssentosOcupados - t.AssentosPreparados,
		Valor:               t.Valor,
	}
}

func HandlerEmpresa(e configuracao.Empresa) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/empresa", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			rejeitarMetodo(w, http.MethodGet)
			return
		}
		escreverJSON(w, http.StatusOK, e)
	})
	return mux
}

// HandlerEmpresaComGerenciador declara os Endpoints da API REST (Comunicação Server-to-Server)
func HandlerEmpresaComGerenciador(e configuracao.Empresa, g *dominio.GerenciadorDeRotas, configuracoes ...configuracao.Configuracao) http.Handler {
	chaveHMAC := ""
	if len(configuracoes) > 0 {
		chaveHMAC = configuracoes[0].ChaveHMAC
	}
	mux := http.NewServeMux()

	mux.HandleFunc("/api/empresa", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			rejeitarMetodo(w, http.MethodGet)
			return
		}
		escreverJSON(w, http.StatusOK, e)
	})

	mux.HandleFunc("/api/v1/empresa", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			rejeitarMetodo(w, http.MethodGet)
			return
		}
		escreverJSON(w, http.StatusOK, e)
	})

	mux.HandleFunc("/api/v1/trechos/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			rejeitarMetodo(w, http.MethodGet)
			return
		}
		trechoID := strings.TrimPrefix(r.URL.Path, "/api/v1/trechos/")
		if trechoID == "" {
			escreverJSON(w, http.StatusNotFound, RespostaErroRest{Erro: "trecho não encontrado"})
			return
		}
		trecho, existe := g.ObterTrecho(trechoID)
		if !existe {
			escreverJSON(w, http.StatusNotFound, RespostaErroRest{Erro: "trecho não encontrado"})
			return
		}
		escreverJSON(w, http.StatusOK, trechoRest(e, *trecho))
	})

	mux.HandleFunc("/api/v1/itinerarios/buscar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			rejeitarMetodo(w, http.MethodPost)
			return
		}
		var req RequisicaoBuscaRest
		decodificador := json.NewDecoder(r.Body)
		decodificador.DisallowUnknownFields()
		if err := decodificador.Decode(&req); err != nil {
			escreverJSON(w, http.StatusBadRequest, RespostaErroRest{Erro: "corpo JSON inválido"})
			return
		}
		if strings.TrimSpace(req.Origem) == "" || strings.TrimSpace(req.Destino) == "" || strings.TrimSpace(req.Data) == "" {
			escreverJSON(w, http.StatusUnprocessableEntity, RespostaErroRest{Erro: "origem, destino e data são obrigatórios"})
			return
		}

		itinerarios := g.BuscarItinerarios(req.Origem, req.Destino, req.Data)
		resposta := RespostaBuscaRest{EmpresaID: e.ID, Itinerarios: make([]ItinerarioRest, 0)}

		trechosAdicionados := make(map[string]bool)
		for _, itinerario := range itinerarios {
			trechos := make([]TrechoRest, 0, len(itinerario.Trechos))
			for _, t := range itinerario.Trechos {
				tRest := trechoRest(e, t)
				trechos = append(trechos, tRest)
				trechosAdicionados[t.ID] = true
			}
			resposta.Itinerarios = append(resposta.Itinerarios, ItinerarioRest{
				ID: itinerario.ID, Trechos: trechos,
				ValorTotal:          itinerario.ValorTotal,
				AssentosDisponiveis: itinerario.AssentosDisponivel,
			})
		}

		// Adiciona também trechos avulsos daquela data, ignorando os que já formaram itinerários
		for _, t := range g.Trechos {
			if trechosAdicionados[t.ID] {
				continue
			}

			livres := t.AssentosTotais - t.AssentosOcupados - t.AssentosPreparados
			if t.Data == req.Data && livres > 0 {
				tRest := trechoRest(e, *t)
				resposta.Itinerarios = append(resposta.Itinerarios, ItinerarioRest{
					ID:                  fmt.Sprintf("itin_seg_%s", t.ID),
					Trechos:             []TrechoRest{tRest},
					ValorTotal:          t.Valor,
					AssentosDisponiveis: livres,
				})
			}
		}

		escreverJSON(w, http.StatusOK, resposta)
	})

	mux.HandleFunc("/api/v1/itinerarios/buscar-distribuido", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			rejeitarMetodo(w, http.MethodPost)
			return
		}
		var req RequisicaoBuscaRest
		decodificador := json.NewDecoder(r.Body)
		decodificador.DisallowUnknownFields()
		if err := decodificador.Decode(&req); err != nil {
			escreverJSON(w, http.StatusBadRequest, RespostaErroRest{Erro: "corpo JSON inválido"})
			return
		}
		if strings.TrimSpace(req.Origem) == "" || strings.TrimSpace(req.Destino) == "" || strings.TrimSpace(req.Data) == "" {
			escreverJSON(w, http.StatusUnprocessableEntity, RespostaErroRest{Erro: "origem, destino e data são obrigatórios"})
			return
		}
		if len(configuracoes) == 0 {
			escreverJSON(w, http.StatusOK, RespostaBuscaDistribuida{EmpresaID: e.ID})
			return
		}
		servidorDistribuido := &Servidor{Gerenciador: g, Configuracao: &configuracoes[0]}
		escreverJSON(w, http.StatusOK, servidorDistribuido.BuscarDistribuido(req.Origem, req.Destino, req.Data))
	})

	// Endpoint central que processa os Verbos do Two-Phase Commit distribuído
	mux.HandleFunc("/api/v1/transacoes/", func(w http.ResponseWriter, r *http.Request) {
		caminho := strings.TrimPrefix(r.URL.Path, "/api/v1/transacoes/")
		partes := strings.Split(strings.Trim(caminho, "/"), "/")
		if len(partes) == 0 || partes[0] == "" {
			escreverJSON(w, http.StatusNotFound, RespostaErroRest{Erro: "transação não encontrada"})
			return
		}
		txID := partes[0]

		if len(partes) == 1 && r.Method == http.MethodGet {
			tx, existe := g.ConsultarTransacaoLocal(txID)
			if !existe {
				escreverJSON(w, http.StatusNotFound, RespostaErroRest{Erro: "transação não encontrada"})
				return
			}
			escreverJSON(w, http.StatusOK, tx)
			return
		}

		if len(partes) != 2 {
			escreverJSON(w, http.StatusNotFound, RespostaErroRest{Erro: "recurso de transação inválido"})
			return
		}
		acao := partes[1]
		if r.Method != http.MethodPost {
			rejeitarMetodo(w, http.MethodPost)
			return
		}

		if chaveHMAC != "" && r.Method == http.MethodPost {
			corpo, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			if err != nil {
				escreverJSON(w, http.StatusBadRequest, RespostaErroRest{Erro: "não foi possível ler o corpo"})
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(corpo))
			if !ValidarAssinatura(chaveHMAC, r, corpo) {
				escreverJSON(w, http.StatusUnauthorized, RespostaErroRest{Erro: "assinatura HMAC inválida ou vencida"})
				return
			}
		}

		if acao == "prepare" {
			var tx dominio.TransacaoLocal
			decodificador := json.NewDecoder(r.Body)
			decodificador.DisallowUnknownFields()
			if err := decodificador.Decode(&tx); err != nil {
				escreverJSON(w, http.StatusBadRequest, RespostaErroRest{Erro: "corpo JSON inválido"})
				return
			}
			if tx.ID == "" {
				tx.ID = txID
			}
			if tx.ID != txID {
				escreverJSON(w, http.StatusConflict, RespostaErroRest{Erro: "tx_id da URL difere do corpo"})
				return
			}
			tx.EmpresaID = e.ID
			resultado, err := g.PrepareReservaLocal(tx)
			if err != nil {
				if _, existe := g.ConsultarTransacaoLocal(txID); existe && resultado.Estado == dominio.EstadoTransacaoAbortado {
					escreverJSON(w, http.StatusConflict, resultado)
					return
				}
				escreverJSON(w, http.StatusConflict, RespostaErroRest{Erro: err.Error()})
				return
			}
			escreverJSON(w, http.StatusOK, resultado)
			return
		}

		var decisao DecisaoTransacaoRest
		decodificador := json.NewDecoder(r.Body)
		decodificador.DisallowUnknownFields()
		if err := decodificador.Decode(&decisao); err != nil {
			escreverJSON(w, http.StatusBadRequest, RespostaErroRest{Erro: "corpo JSON inválido"})
			return
		}
		if decisao.ID != "" && decisao.ID != txID {
			escreverJSON(w, http.StatusConflict, RespostaErroRest{Erro: "tx_id da URL difere do corpo"})
			return
		}

		switch acao {
		case "commit":
			resultado, err := g.CommitReservaLocal(txID)
			if err != nil {
				escreverJSON(w, http.StatusConflict, RespostaErroRest{Erro: err.Error()})
				return
			}
			escreverJSON(w, http.StatusOK, resultado)
		case "cancelar":
			resultado, err := g.CancelarReservaLocal(txID)
			if err != nil {
				escreverJSON(w, http.StatusConflict, RespostaErroRest{Erro: err.Error()})
				return
			}
			escreverJSON(w, http.StatusOK, resultado)
		case "abort":
			resultado, err := g.AbortReservaLocal(txID, decisao.Motivo)
			if err != nil {
				escreverJSON(w, http.StatusConflict, RespostaErroRest{Erro: err.Error()})
				return
			}
			escreverJSON(w, http.StatusOK, resultado)
		// forcar_cancelamento: Acionado quando um motorista limpa as rotas, invalidando
		// viagens de passageiros que haviam confirmado multi-trechos. Propaga em cascata o Cancelar.
		case "forcar_cancelamento":
			if len(configuracoes) > 0 {
				if itens, existe := g.RemoverReservaForcada(txID); existe {
					for _, item := range itens {
						if item.EmpresaID == e.ID {
							_, _ = g.CancelarReservaLocal(txID)
							continue
						}
						for _, par := range configuracoes[0].Pares {
							if par.ID == item.EmpresaID {
								cliente := NovoClienteREST(e.ID, chaveHMAC, 1500*time.Millisecond)
								_, _, _ = cliente.ChamarComRepeticao(http.MethodPost,
									strings.TrimRight(par.URL, "/")+"/api/v1/transacoes/"+txID+"/cancelar",
									txID, DecisaoTransacaoRest{ID: txID}, 3)
							}
						}
					}
				}
			}
			escreverJSON(w, http.StatusOK, map[string]string{"status": "reserva distribuída forçadamente cancelada"})
		default:
			escreverJSON(w, http.StatusNotFound, RespostaErroRest{Erro: "ação de transação inválida"})
		}
	})

	// Endpoints da Blockchain de Consórcio (Consenso e Auditoria)
	mux.HandleFunc("/api/v1/blocos/cadeia", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			rejeitarMetodo(w, http.MethodGet)
			return
		}
		if len(configuracoes) == 0 {
			escreverJSON(w, http.StatusOK, []blockchain.Bloco{})
			return
		}
		srv := &Servidor{Gerenciador: g, Configuracao: &configuracoes[0]}
		if err := srv.InicializarBlockchain(); err != nil {
			escreverJSON(w, http.StatusServiceUnavailable, RespostaErroRest{Erro: "consenso sem chaves estáveis configuradas"})
			return
		}
		escreverJSON(w, http.StatusOK, srv.Consenso.Cadeia.ObterTodosBlocos())
	})

	mux.HandleFunc("/api/v1/blocos/propor", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			rejeitarMetodo(w, http.MethodPost)
			return
		}
		if len(configuracoes) == 0 {
			escreverJSON(w, http.StatusServiceUnavailable, RespostaErroRest{Erro: "consenso não configurado"})
			return
		}
		var req RequisicaoPropostaBloco
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			escreverJSON(w, http.StatusBadRequest, RespostaErroRest{Erro: "JSON inválido"})
			return
		}

		srv := &Servidor{Gerenciador: g, Configuracao: &configuracoes[0]}
		if err := srv.InicializarBlockchain(); err != nil {
			escreverJSON(w, http.StatusServiceUnavailable, RespostaErroRest{Erro: "consenso sem chaves estáveis configuradas"})
			return
		}

		// 1. Verifica hash e assinaturas das transações do bloco proposto
		hashCalc, err := blockchain.CalcularHashBloco(req.Bloco)
		if err != nil || hashCalc != req.Bloco.HashAtual {
			escreverJSON(w, http.StatusOK, RespostaVotoBloco{Aprovado: false, EmpresaID: e.ID, Motivo: "hash do bloco inválido"})
			return
		}
		pubProponente, proponenteConhecido := srv.Consenso.ChavesEmpresas[req.Bloco.ProponenteID]
		assinaturaProponente := req.Bloco.AssinaturasValidadores[req.Bloco.ProponenteID]
		if !proponenteConhecido || !blockchain.VerificarAssinaturaBloco(req.Bloco.HashAtual, pubProponente, assinaturaProponente) {
			escreverJSON(w, http.StatusOK, RespostaVotoBloco{Aprovado: false, EmpresaID: e.ID, Motivo: "assinatura do proponente inválida"})
			return
		}
		ultimo := srv.Consenso.Cadeia.ObterUltimoBloco()
		if req.Bloco.Indice != ultimo.Indice+1 || req.Bloco.HashAnterior != ultimo.HashAtual {
			escreverJSON(w, http.StatusOK, RespostaVotoBloco{Aprovado: false, EmpresaID: e.ID, Motivo: "bloco fora de sequência"})
			return
		}
		if err := srv.Consenso.Cadeia.ValidarTransacoesParaNovoBloco(req.Bloco.Transacoes); err != nil {
			escreverJSON(w, http.StatusOK, RespostaVotoBloco{Aprovado: false, EmpresaID: e.ID, Motivo: err.Error()})
			return
		}

		// 2. Assina o hash e devolve o voto positivo
		assinatura, err := blockchain.AssinarHashBloco(req.Bloco.HashAtual, srv.Consenso.ChavePrivada)
		if err != nil {
			escreverJSON(w, http.StatusInternalServerError, RespostaErroRest{Erro: err.Error()})
			return
		}
		escreverJSON(w, http.StatusOK, RespostaVotoBloco{
			Aprovado:   true,
			EmpresaID:  e.ID,
			Assinatura: assinatura,
		})
	})

	mux.HandleFunc("/api/v1/blocos/confirmar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			rejeitarMetodo(w, http.MethodPost)
			return
		}
		if len(configuracoes) == 0 {
			escreverJSON(w, http.StatusServiceUnavailable, RespostaErroRest{Erro: "consenso não configurado"})
			return
		}
		var bloco blockchain.Bloco
		if err := json.NewDecoder(r.Body).Decode(&bloco); err != nil {
			escreverJSON(w, http.StatusBadRequest, RespostaErroRest{Erro: "JSON inválido"})
			return
		}
		srv := &Servidor{Gerenciador: g, Configuracao: &configuracoes[0]}
		if err := srv.InicializarBlockchain(); err != nil {
			escreverJSON(w, http.StatusServiceUnavailable, RespostaErroRest{Erro: "consenso sem chaves estáveis configuradas"})
			return
		}

		if err := srv.Consenso.Cadeia.AdicionarBloco(bloco, srv.Consenso.ChavesEmpresas, srv.Consenso.QuorumMinimo); err != nil {
			escreverJSON(w, http.StatusConflict, RespostaErroRest{Erro: err.Error()})
			return
		}
		escreverJSON(w, http.StatusOK, map[string]string{"status": "bloco anexado ao ledger"})
	})

	// Endpoint de consulta de Chave Pública Ed25519 de usuários locais (para split de pagamento e avaliações)
	mux.HandleFunc("/api/v1/usuarios/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			rejeitarMetodo(w, http.MethodGet)
			return
		}
		caminho := strings.TrimPrefix(r.URL.Path, "/api/v1/usuarios/")
		partes := strings.Split(strings.Trim(caminho, "/"), "/")
		if len(partes) != 2 || partes[0] == "" || partes[1] != "chave" {
			escreverJSON(w, http.StatusNotFound, RespostaErroRest{Erro: "recurso de usuário inválido"})
			return
		}
		usuario, existe := g.ObterUsuario(partes[0])
		if !existe || usuario.ChavePublica == "" {
			escreverJSON(w, http.StatusNotFound, RespostaErroRest{Erro: "usuário ou chave pública não encontrada"})
			return
		}
		escreverJSON(w, http.StatusOK, RespostaChaveUsuario{
			UsuarioID:    usuario.ID,
			EmpresaID:    e.ID,
			ChavePublica: usuario.ChavePublica,
		})
	})

	return mux
}

// Executar faz o Bind nas portas com goroutines independentes.
// Uma escuta tráfego REST (Servidor<->Servidor) e a outra escuta chamadas TCP (CLI->Servidor)
func (s *Servidor) Executar(c configuracao.Configuracao) error {
	if s.erroInicializacao != nil {
		return fmt.Errorf("inicializar blockchain: %w", s.erroInicializacao)
	}
	if s.Consenso == nil {
		return fmt.Errorf("blockchain não inicializada; confira as chaves Ed25519 e as chaves públicas dos pares")
	}
	if err := c.Validar(); err != nil {
		return err
	}
	tcp, err := net.Listen("tcp", c.EnderecoTCP)
	if err != nil {
		return fmt.Errorf("abrir TCP: %w", err)
	}
	defer tcp.Close()
	hl, err := net.Listen("tcp", c.EnderecoHTTP)
	if err != nil {
		return fmt.Errorf("abrir HTTP: %w", err)
	}
	defer hl.Close()
	hs := &http.Server{
		Handler:           HandlerEmpresaComGerenciador(c.Empresa, s.Gerenciador, c),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	defer hs.Close()
	erros := make(chan error, 2)
	go func() { erros <- hs.Serve(hl) }()
	go func() { erros <- s.atenderConexoes(tcp) }()
	return <-erros
}

func (s *Servidor) atenderConexoes(listener net.Listener) error {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		go s.atenderCliente(conn) // Goroutine injetada para suportar clientes TCP simultâneos
	}
}

func (s *Servidor) HandlerREST(c configuracao.Configuracao) http.Handler {
	return HandlerEmpresaComGerenciador(c.Empresa, s.Gerenciador, c)
}
