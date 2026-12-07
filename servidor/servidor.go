package servidor

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"projeto_redes/blockchain"
	"projeto_redes/configuracao"
	"projeto_redes/dominio"
	"projeto_redes/protocolo"
)

type Servidor struct {
	Gerenciador       *dominio.GerenciadorDeRotas
	Configuracao      *configuracao.Configuracao
	Consenso          *blockchain.GerenciadorConsenso
	erroInicializacao error

	muConsenso sync.Mutex
	muLamport  sync.Mutex
	Lamport    uint64 // Relógio Lógico para marcação temporal distribuída e eventual ordenação causal
	muSessoes  sync.Mutex
	sessoes    map[string]sessaoUsuario
}

type sessaoUsuario struct {
	UsuarioID string
	ExpiraEm  time.Time
}

func (s *Servidor) criarSessao(usuarioID string) (string, error) {
	segredo := make([]byte, 32)
	if _, err := rand.Read(segredo); err != nil {
		return "", err
	}
	token := hex.EncodeToString(segredo)
	s.muSessoes.Lock()
	defer s.muSessoes.Unlock()
	if s.sessoes == nil {
		s.sessoes = make(map[string]sessaoUsuario)
	}
	s.sessoes[token] = sessaoUsuario{UsuarioID: usuarioID, ExpiraEm: time.Now().Add(8 * time.Hour)}
	return token, nil
}

func (s *Servidor) sessaoValida(token, usuarioID string) bool {
	s.muSessoes.Lock()
	defer s.muSessoes.Unlock()
	sessao, ok := s.sessoes[token]
	if ok && time.Now().Before(sessao.ExpiraEm) && sessao.UsuarioID == usuarioID {
		return true
	}
	if ok {
		delete(s.sessoes, token)
	}
	return false
}

func requerSessao(tipoAcao string) bool {
	return tipoAcao != "LOGIN" && tipoAcao != "CADASTRAR_USUARIO" && tipoAcao != "BUSCAR_ITINERARIO"
}

func NovoServidor() *Servidor {
	Gerenciador := dominio.NovoGerenciador()
	return &Servidor{Gerenciador: Gerenciador}
}

func (s *Servidor) Iniciar(porta string) {
	listener, err := net.Listen("tcp", ":"+porta)
	if err != nil {
		fmt.Printf("Erro ao iniciar o servidor na porta %s: %v\n", porta, err)
		return
	}
	defer listener.Close()
	fmt.Printf("Servidor TCP rodando e escutando na porta %s\n", porta)
	for {
		conn, err := listener.Accept()
		if err != nil {
			fmt.Println("Erro ao aceitar conexão:", err)
			continue
		}
		go s.atenderCliente(conn)
	}
}

// atenderCliente representa a camada de Aplicação Socket. Ele utiliza
// '\n' como limitador do final de stream do payload JSON.
func (s *Servidor) atenderCliente(conn net.Conn) {
	defer conn.Close()

	reader := bufio.NewReader(conn)
	mensagemBytes, err := reader.ReadBytes('\n')
	if err != nil {
		fmt.Println("Erro ao ler mensagem do cliente:", err)
		return
	}

	var req protocolo.Requisicao
	err = json.Unmarshal(mensagemBytes, &req)
	if err != nil {
		fmt.Println("Erro ao desserializar a requisição:", err)
		s.enviarResposta(conn, protocolo.Resposta{Sucesso: false, Mensagem: "JSON inválida"})
		return
	}
	fmt.Printf("[REDE] Ação recebida: %s do usuário: %s\n", req.TipoAcao, req.IDUsuario)
	if requerSessao(req.TipoAcao) && !s.sessaoValida(req.TokenSessao, req.IDUsuario) {
		s.enviarResposta(conn, protocolo.Resposta{Sucesso: false, Mensagem: "Sessão inválida ou expirada; faça login novamente."})
		return
	}

	var resp protocolo.Resposta

	switch req.TipoAcao {

	case "CADASTRAR_USUARIO":
		idGerado, err := s.Gerenciador.CadastrarUsuario(req.Nome, req.Senha, req.Tipo)
		if err != nil {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: err.Error()}
		} else {
			resp = protocolo.Resposta{
				Sucesso:   true,
				Mensagem:  fmt.Sprintf("Usuário cadastrado com sucesso! Seu ID gerado é: %s", idGerado),
				DadosJSON: idGerado,
			}
		}

	case "LOGIN":
		valido, usuario := s.Gerenciador.Autenticar(req.IDUsuario, req.Senha, req.TipoUsuario)
		if !valido {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: "ID, senha incorretos ou tipo de conta incompatível."}
		} else {
			token, err := s.criarSessao(req.IDUsuario)
			if err != nil {
				resp = protocolo.Resposta{Sucesso: false, Mensagem: "Não foi possível criar sessão segura."}
				break
			}
			resp = protocolo.Resposta{
				Sucesso:   true,
				Mensagem:  fmt.Sprintf("Login realizado com sucesso! Bem-vindo, %s.", usuario.Nome),
				DadosJSON: token,
			}
		}

	case "BUSCAR_ITINERARIO":
		itinerarios := s.Gerenciador.BuscarItinerarios(req.Origem, req.Destino, req.Data)
		if s.Configuracao != nil {
			busca := s.BuscarDistribuido(req.Origem, req.Destino, req.Data)
			itinerariosDistribuidos := make([]dominio.Itinerario, 0, len(busca.Caminhos))
			for _, caminho := range busca.Caminhos {
				trechos := make([]dominio.Trecho, 0, len(caminho.Trechos))
				for _, trechoRest := range caminho.Trechos {
					trechos = append(trechos, dominio.Trecho{
						ID:             trechoRest.TrechoID,
						RotaID:         trechoRest.RotaID,
						MotoristaID:    trechoRest.MotoristaID,
						Origem:         trechoRest.Origem,
						Destino:        trechoRest.Destino,
						Data:           trechoRest.Data,
						HorarioSaida:   trechoRest.HorarioSaida,
						HorarioChegada: trechoRest.HorarioChegada,
						AssentosTotais: trechoRest.AssentosDisponiveis,
						Valor:          trechoRest.Valor,
						EmpresaID:      trechoRest.EmpresaID,
						Recurso:        trechoRest.Recurso,
					})
				}
				itinerariosDistribuidos = append(itinerariosDistribuidos, dominio.Itinerario{
					ID:                 caminho.ID,
					Trechos:            trechos,
					ValorTotal:         caminho.ValorTotal,
					AssentosDisponivel: caminho.AssentosDisponiveis,
				})
			}
			itinerarios = itinerariosDistribuidos
		}
		dadosBytes, _ := json.Marshal(itinerarios)
		resp = protocolo.Resposta{
			Sucesso: true, Mensagem: fmt.Sprintf("Encontrados %d itinerários.", len(itinerarios)),
			DadosJSON: string(dadosBytes),
		}

	case "LISTAR_ROTAS_MOTORISTA":
		rotas := s.Gerenciador.ListarRotasMotorista(req.IDUsuario)
		bytesData, _ := json.Marshal(rotas)
		resp = protocolo.Resposta{
			Sucesso:   true,
			Mensagem:  fmt.Sprintf("Encontradas %d rotas.", len(rotas)),
			DadosJSON: string(bytesData),
		}

	case "CANCELAR_ROTA":
		sucesso, msg, afetadas := s.Gerenciador.CancelarRotaMotorista(req.IDUsuario, req.IDRota)
		if sucesso && s.Configuracao != nil && len(afetadas) > 0 {
			cliente := NovoClienteREST(s.Configuracao.Empresa.ID, s.Configuracao.ChaveHMAC, 1500*time.Millisecond)
			urls := make(map[string]string)
			for _, par := range s.Configuracao.Pares {
				urls[par.ID] = par.URL
			}
			urls[s.Configuracao.Empresa.ID] = s.Configuracao.Empresa.URL

			for _, af := range afetadas {
				if af.CoordenadorID == s.Configuracao.Empresa.ID {
					if resAfetada, okRes := s.Gerenciador.ObterReserva(af.TxID); okRes {
						_ = s.ProcessarCancelamentoNaBlockchain(resAfetada, true, false)
					}
					// Nós somos o coordenador! O motorista era nosso mesmo.
					// Deletamos a reserva do passageiro local e mandamos as outras empresas liberarem a vaga.
					if itens, existe := s.Gerenciador.RemoverReservaForcada(af.TxID); existe {
						for _, item := range itens {
							if item.EmpresaID == s.Configuracao.Empresa.ID {
								_, _ = s.Gerenciador.CancelarReservaLocal(af.TxID)
							} else if url, ok := urls[item.EmpresaID]; ok {
								_, _, _ = cliente.ChamarComRepeticao(http.MethodPost,
									strings.TrimRight(url, "/")+"/api/v1/transacoes/"+af.TxID+"/cancelar",
									af.TxID, DecisaoTransacaoRest{ID: af.TxID}, 3)
							}
						}
					}
				} else if url, ok := urls[af.CoordenadorID]; ok {
					// O Coordenador da reserva é outro servidor! Avisamos ele para forçar o cancelamento em cascata.
					_, _, _ = cliente.ChamarComRepeticao(http.MethodPost,
						strings.TrimRight(url, "/")+"/api/v1/transacoes/"+af.TxID+"/forcar_cancelamento",
						af.TxID, DecisaoTransacaoRest{ID: af.TxID}, 3)
				}
			}
		}
		resp = protocolo.Resposta{Sucesso: sucesso, Mensagem: msg}

	case "RESERVAR_ITINERARIO":
		if len(req.ItensTrecho) > 0 && s.Configuracao != nil {
			itens := make([]dominio.ItemTransacao, 0, len(req.ItensTrecho))
			trechosDet := make([]dominio.Trecho, 0, len(req.ItensTrecho))
			var valorTotal float64

			for _, item := range req.ItensTrecho {
				itens = append(itens, dominio.ItemTransacao{
					EmpresaID: item.EmpresaID, TrechoID: item.TrechoID, Quantidade: item.Quantidade,
				})
				trechosDet = append(trechosDet, dominio.Trecho{
					ID:             item.TrechoID,
					EmpresaID:      item.EmpresaID,
					Origem:         item.Origem,
					Destino:        item.Destino,
					Data:           item.Data,
					HorarioSaida:   item.HorarioSaida,
					HorarioChegada: item.HorarioChegada,
					Valor:          item.Valor,
					MotoristaID:    item.MotoristaID,
				})
				valorTotal += item.Valor
			}

			tx, err := s.ExecutarReservaDistribuida(req.IDUsuario, itens, trechosDet, valorTotal)
			if err != nil {
				resp = protocolo.Resposta{Sucesso: false, Mensagem: err.Error(), DadosJSON: tx.ID}
			} else {
				resp = protocolo.Resposta{
					Sucesso: true, Mensagem: "Itinerário reservado com sucesso!",
					DadosJSON: tx.ID,
				}
			}
			break
		}
		sucesso, msg, resID := s.Gerenciador.ReservarItinerarioComID(req.IDUsuario, req.IDsTrechos)
		resp = protocolo.Resposta{
			Sucesso: sucesso, Mensagem: fmt.Sprintf("%s (ID da Reserva: %s)", msg, resID), DadosJSON: resID,
		}

	case "LISTAR_RESERVAS_PASSAGEIRO":
		reservas := s.Gerenciador.ListarReservasPassageiro(req.IDUsuario)
		bytesData, _ := json.Marshal(reservas)
		resp = protocolo.Resposta{
			Sucesso:   true,
			Mensagem:  fmt.Sprintf("Encontradas %d reservas.", len(reservas)),
			DadosJSON: string(bytesData),
		}

	case "CANCELAR_RESERVA":
		if s.Configuracao != nil {
			if resCancelada, okRes := s.Gerenciador.ObterReserva(req.IDReserva); okRes && resCancelada.PassageiroID == req.IDUsuario {
				// O cliente não escolhe se o cancelamento é tardio; o servidor calcula pelo horário da viagem.
				if errBc := s.ProcessarCancelamentoNaBlockchain(resCancelada, false, false); errBc != nil {
					resp = protocolo.Resposta{Sucesso: false, Mensagem: "Erro ao processar cancelamento na blockchain: " + errBc.Error()}
					break
				}
			}
			if itens, existe := s.Gerenciador.RemoverReservaDistribuida(req.IDUsuario, req.IDReserva); existe {
				for _, item := range itens {
					if item.EmpresaID == s.Configuracao.Empresa.ID {
						_, _ = s.Gerenciador.CancelarReservaLocal(req.IDReserva)
						continue
					}
					for _, par := range s.Configuracao.Pares {
						if par.ID == item.EmpresaID {
							cliente := NovoClienteREST(s.Configuracao.Empresa.ID, s.Configuracao.ChaveHMAC, 1500*time.Millisecond)
							_, _, _ = cliente.ChamarComRepeticao(http.MethodPost,
								strings.TrimRight(par.URL, "/")+"/api/v1/transacoes/"+req.IDReserva+"/cancelar",
								req.IDReserva, DecisaoTransacaoRest{ID: req.IDReserva}, 3)
						}
					}
				}
				resp = protocolo.Resposta{Sucesso: true, Mensagem: "Reserva distribuída cancelada."}
				break
			}
		}
		sucesso, msg := s.Gerenciador.CancelarReservaPassageiro(req.IDUsuario, req.IDReserva)
		resp = protocolo.Resposta{Sucesso: sucesso, Mensagem: msg}

	case "CADASTRAR_ROTA":
		if req.IDUsuario == "" {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: "Usuário não autenticado."}
			break
		}

		var paradasDominio []dominio.ParadaRota
		for _, p := range req.Paradas {
			paradasDominio = append(paradasDominio, dominio.ParadaRota{
				Cidade:         p.Cidade,
				HorarioSaida:   p.HorarioSaida,
				AssentosTotais: p.AssentosTotais,
				Valor:          p.Valor,
			})
		}

		idsGerados := s.Gerenciador.CadastrarRotaCompleta(req.IDUsuario, req.Data, paradasDominio)

		if len(idsGerados) == 0 {
			resp = protocolo.Resposta{
				Sucesso:  false,
				Mensagem: "A rota precisa ter pelo menos origem e destino (2 paradas).",
			}
		} else {
			resp = protocolo.Resposta{
				Sucesso:   true,
				Mensagem:  fmt.Sprintf("Rota cadastrada com sucesso! Foram gerados %d trechos independentes.", len(idsGerados)),
				DadosJSON: fmt.Sprintf("%v", idsGerados),
			}
		}

	// Cases para o 3° Problema
	case "RECARREGAR_TOKENS":
		bloco, err := s.RecarregarTokensPassageiro(req.IDUsuario, req.Valor)
		if err != nil {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: err.Error()}
		} else {
			resp = protocolo.Resposta{
				Sucesso:   true,
				Mensagem:  fmt.Sprintf("Recarga de %.2f tokens confirmada no Bloco #%d!", req.Valor, bloco.Indice),
				DadosJSON: bloco.HashAtual,
			}
		}

	case "CONCLUIR_VIAGEM":
		bloco, err := s.ConcluirViagemEDistribuirPagamento(req.IDUsuario, req.IDReserva)
		if err != nil {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: err.Error()}
		} else {
			resp = protocolo.Resposta{
				Sucesso:   true,
				Mensagem:  fmt.Sprintf("Viagem concluída e pagamento distribuído aos motoristas no Bloco #%d!", bloco.Indice),
				DadosJSON: bloco.HashAtual,
			}
		}

	case "AVALIAR_USUARIO":
		bloco, err := s.AvaliarUsuarioNaBlockchain(req.IDUsuario, req.EmpresaAlvo, req.IDAlvo, req.IDReserva, req.Nota)
		if err != nil {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: err.Error()}
		} else {
			resp = protocolo.Resposta{
				Sucesso:   true,
				Mensagem:  fmt.Sprintf("Avaliação (nota %d) registrada permanentemente no Bloco #%d!", req.Nota, bloco.Indice),
				DadosJSON: bloco.HashAtual,
			}
		}

	case "REGISTRAR_OCORRENCIA":
		bloco, err := s.RegistrarOcorrenciaNaBlockchain(req.IDUsuario, req.EmpresaAlvo, req.IDAlvo, req.IDReserva, req.Evento)
		if err != nil {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: err.Error()}
		} else {
			resp = protocolo.Resposta{Sucesso: true, Mensagem: "Ocorrência registrada de forma permanente no ledger.", DadosJSON: bloco.HashAtual}
		}

	case "MIGRAR_REPUTACAO":
		bloco, err := s.MigrarReputacaoNaBlockchain(req.IDUsuario, req.EmpresaAlvo, req.IDAlvo)
		if err != nil {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: err.Error()}
		} else {
			resp = protocolo.Resposta{Sucesso: true, Mensagem: "Identidade vinculada; a reputação pública seguirá a nova chave.", DadosJSON: bloco.HashAtual}
		}

	case "CONSULTAR_CARTEIRA":
		if s.Consenso == nil {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: "Blockchain não inicializada."}
			break
		}
		alvoID := req.IDUsuario
		if req.IDAlvo != "" {
			alvoID = req.IDAlvo
		}
		s.SincronizarBlockchain()
		if err := blockchain.ValidarCadeiaCompleta(s.Consenso.Cadeia.ObterTodosBlocos(), s.Consenso.ChavesEmpresas, s.Consenso.QuorumMinimo); err != nil {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: "Cadeia não íntegra; consulta de saldo bloqueada: " + err.Error()}
			break
		}
		pubAlvo, err := s.obterChavePublicaUsuario(req.EmpresaAlvo, alvoID)
		if err != nil {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: err.Error()}
			break
		}
		conta, err := s.Consenso.Cadeia.ConsultarContaUsuario(pubAlvo)
		if err != nil {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: err.Error()}
			break
		}
		dados, _ := json.Marshal(map[string]interface{}{
			"usuario_id":       alvoID,
			"chave_publica":    conta.ChavePublica,
			"saldo_disponivel": conta.SaldoDisponivel,
			"saldo_bloqueado":  conta.SaldoBloqueado,
			"media_reputacao":  conta.MediaReputacao(),
			"total_avaliacoes": conta.TotalAvaliacoes,
			"ocorrencias":      conta.Ocorrencias,
		})
		resp = protocolo.Resposta{
			Sucesso:   true,
			Mensagem:  fmt.Sprintf("Saldo Livre: %.2f | Bloqueado (Escrow): %.2f | Reputação: %.2f (%d avaliações)", conta.SaldoDisponivel, conta.SaldoBloqueado, conta.MediaReputacao(), conta.TotalAvaliacoes),
			DadosJSON: string(dados),
		}

	case "AUDITAR_BLOCKCHAIN":
		if s.Consenso == nil {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: "Blockchain não inicializada."}
			break
		}
		s.SincronizarBlockchain()
		blocos := s.Consenso.Cadeia.ObterTodosBlocos()
		if err := blockchain.ValidarCadeiaCompleta(blocos, s.Consenso.ChavesEmpresas, s.Consenso.QuorumMinimo); err != nil {
			resp = protocolo.Resposta{Sucesso: false, Mensagem: "Auditoria falhou; cadeia inválida: " + err.Error()}
			break
		}
		dados, _ := json.Marshal(blocos)
		resp = protocolo.Resposta{
			Sucesso:   true,
			Mensagem:  fmt.Sprintf("Auditoria concluída: cadeia íntegra com %d blocos validados.", len(blocos)),
			DadosJSON: string(dados),
		}

	default:
		resp = protocolo.Resposta{Sucesso: false, Mensagem: "Ação desconhecida"}
	}

	s.enviarResposta(conn, resp)
}

func (s *Servidor) enviarResposta(conn net.Conn, resp protocolo.Resposta) {
	bytesResp, _ := json.Marshal(resp)
	conn.Write(append(bytesResp, '\n'))
}
