// Sistema-de-Caronas/cmd/cliente/main.go
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"projeto_redes/blockchain"
	"projeto_redes/dominio"
	"projeto_redes/protocolo"
	"strconv"
	"strings"
	"time"
)

var enderecoServidor = "127.0.0.1:8080"
var tokenSessao string

func main() {
	reader := bufio.NewReader(os.Stdin)

	if len(os.Args) > 1 {
		enderecoServidor = os.Args[1]
	} else {
		fmt.Print("Digite o IP do Servidor (Pressione ENTER para '127.0.0.1:8080'): ")
		ipInput, _ := reader.ReadString('\n')
		ipInput = strings.TrimSpace(ipInput)
		if ipInput != "" {
			if !strings.Contains(ipInput, ":") {
				enderecoServidor = ipInput + ":8080"
			} else {
				enderecoServidor = ipInput
			}
		}
	}

	fmt.Printf("[CONECTANDO] Servidor configurado para: %s\n", enderecoServidor)

	for {
		fmt.Println("\n========================================")
		fmt.Println("      VAIJUNTO - MENU PRINCIPAL         ")
		fmt.Println("========================================")
		fmt.Println("1 - Motorista")
		fmt.Println("2 - Passageiro")
		fmt.Println("0 - Sair")
		fmt.Print("Escolha uma opção: ")

		opcaoStr, _ := reader.ReadString('\n')
		opcaoStr = strings.TrimSpace(opcaoStr)

		if opcaoStr == "0" {
			fmt.Println("Saindo do sistema. Até logo!")
			break
		}

		switch opcaoStr {
		case "1":
			fluxoAutenticacao(reader, "motorista")
		case "2":
			fluxoAutenticacao(reader, "passageiro")
		default:
			fmt.Println("Opção inválida! Tente novamente.")
		}
	}
}

func fluxoAutenticacao(reader *bufio.Reader, tipoUsuario string) {
	for {
		fmt.Printf("\n--- MENU %s ---\n", strings.ToUpper(tipoUsuario))
		fmt.Println("1 - Login")
		fmt.Println("2 - Cadastro")
		fmt.Println("0 - Voltar")
		fmt.Print("Escolha uma opção: ")

		op, _ := reader.ReadString('\n')
		op = strings.TrimSpace(op)

		if op == "0" {
			break
		}

		switch op {
		case "1":
			sucesso, idLogado := realizarLoginComRetorno(reader, tipoUsuario)
			if sucesso {
				if tipoUsuario == "motorista" {
					menuMotorista(reader, idLogado)
				} else {
					menuPassageiro(reader, idLogado)
				}
			}
		case "2":
			realizarCadastro(reader, tipoUsuario)
		default:
			fmt.Println("Opção inválida!")
		}
	}
}

func realizarCadastro(reader *bufio.Reader, tipoUsuario string) {
	fmt.Print("Insira seu Nome Completo: ")
	nome, _ := reader.ReadString('\n')
	nome = strings.TrimSpace(nome)

	fmt.Print("Insira uma Senha: ")
	senha, _ := reader.ReadString('\n')
	senha = strings.TrimSpace(senha)

	req := protocolo.Requisicao{
		TipoAcao:    "CADASTRAR_USUARIO",
		TipoUsuario: tipoUsuario,
		Nome:        nome,
		Senha:       senha,
		Tipo:        tipoUsuario,
	}

	resp, err := enviarRequisicao(req)
	if err != nil {
		fmt.Println("Erro de comunicação com o servidor:", err)
		return
	}

	fmt.Printf("\n[RESPOSTA] %s\n", resp.Mensagem)
	if resp.Sucesso {
		fmt.Printf("-> ANOTE SEU ID DE ACESSO: **%s**\n", resp.DadosJSON)
	}
}

func realizarLoginComRetorno(reader *bufio.Reader, tipoUsuario string) (bool, string) {
	tokenSessao = ""
	fmt.Print("Insira seu ID de Usuário: ")
	idUsuario, _ := reader.ReadString('\n')
	idUsuario = strings.TrimSpace(idUsuario)

	fmt.Print("Insira sua Senha: ")
	senha, _ := reader.ReadString('\n')
	senha = strings.TrimSpace(senha)

	req := protocolo.Requisicao{
		TipoAcao:    "LOGIN",
		TipoUsuario: tipoUsuario,
		IDUsuario:   idUsuario,
		Senha:       senha,
	}

	resp, err := enviarRequisicao(req)
	if err != nil {
		fmt.Println("Erro de comunicação com o servidor:", err)
		return false, ""
	}

	fmt.Printf("\n[RESPOSTA] %s\n", resp.Mensagem)
	if resp.Sucesso {
		tokenSessao = resp.DadosJSON
		return true, idUsuario
	}
	return false, ""
}

func enviarRequisicao(req protocolo.Requisicao) (protocolo.Resposta, error) {
	if req.TipoAcao != "LOGIN" && req.TipoAcao != "CADASTRAR_USUARIO" && req.TipoAcao != "BUSCAR_ITINERARIO" {
		req.TokenSessao = tokenSessao
	}
	conn, err := net.Dial("tcp", enderecoServidor)
	if err != nil {
		return protocolo.Resposta{}, fmt.Errorf("não foi possível conectar ao servidor: %v", err)
	}
	defer conn.Close()

	bytesReq, err := json.Marshal(req)
	if err != nil {
		return protocolo.Resposta{}, err
	}

	_, err = conn.Write(append(bytesReq, '\n'))
	if err != nil {
		return protocolo.Resposta{}, err
	}

	respostaBytes, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return protocolo.Resposta{}, err
	}

	var resp protocolo.Resposta
	err = json.Unmarshal(respostaBytes, &resp)
	if err != nil {
		return protocolo.Resposta{}, err
	}

	return resp, nil
}

// ============================================================================
// MENU DO MOTORISTA (ROTAS + CARTEIRA + AVALIAÇÃO + AUDITORIA BLOCKCHAIN)
// ============================================================================
func menuMotorista(reader *bufio.Reader, idMotorista string) {
	for {
		fmt.Printf("\n--- MOTORISTA LOGADO (%s) ---\n", idMotorista)
		fmt.Println("1 - Adicionar Rota Completa")
		fmt.Println("2 - Minhas Rotas Publicadas")
		fmt.Println("3 - Cancelar Rota Publicada")
		fmt.Println("4 - Minha Carteira e Reputação (Blockchain)")
		fmt.Println("5 - Avaliar Passageiro")
		fmt.Println("6 - Auditar Histórico da Blockchain (Ledger)")
		fmt.Println("7 - Migrar reputação para uma nova empresa")
		fmt.Println("8 - Registrar ausência ou denúncia")
		fmt.Println("0 - Deslogar")
		fmt.Print("Escolha: ")

		op, _ := reader.ReadString('\n')
		op = strings.TrimSpace(op)

		if op == "0" {
			break
		}
		switch op {
		case "1":
			dataViagem := lerDataValida(reader, "Data da Viagem (DD/MM/AAAA): ")

			fmt.Println("\n--- Configuração de Paradas ---")
			var paradas []protocolo.ParadaRequisicao

			horarioAnterior := -1
			i := 1
			for {
				fmt.Printf("\nParada %d:\n", i)
				cidade := lerTextoValido(reader, "  Nome da Cidade: ")

				isUltima := false
				if len(paradas) >= 1 {
					fmt.Print("Deseja adicionar outra parada intermediária após esta? (s/n): ")
					respInterm, _ := reader.ReadString('\n')
					respInterm = strings.TrimSpace(respInterm)
					if strings.ToLower(respInterm) != "s" {
						isUltima = true
					}
				}

				horarioSaida := 0
				assentos := 0
				valor := 0.0

				if !isUltima {
					horarioSaida = lerHorarioValido(reader, "  Horário de Saída (ex: 08:00 ou 800): ", horarioAnterior)
					horarioAnterior = horarioSaida

					assentos = lerIntValido(reader, "  Assentos disponíveis para o trecho que SAI desta cidade: ")
					valor = lerFloatValido(reader, "  Valor em Tokens para o trecho que SAI desta cidade: ")
				}

				paradas = append(paradas, protocolo.ParadaRequisicao{
					Cidade:         cidade,
					HorarioSaida:   horarioSaida,
					AssentosTotais: assentos,
					Valor:          valor,
				})

				if isUltima {
					break
				}
				i++
			}

			if len(paradas) < 2 {
				fmt.Println("Erro: Uma rota precisa ter pelo menos origem e destino.")
				continue
			}

			req := protocolo.Requisicao{
				TipoAcao:    "CADASTRAR_ROTA",
				TipoUsuario: "motorista",
				IDUsuario:   idMotorista,
				Data:        dataViagem,
				Paradas:     paradas,
			}

			resp, err := enviarRequisicao(req)
			if err != nil {
				fmt.Println("Erro de comunicação:", err)
				continue
			}
			fmt.Printf("\n[RESPOSTA] %s\n", resp.Mensagem)

		case "2":
			req := protocolo.Requisicao{TipoAcao: "LISTAR_ROTAS_MOTORISTA", IDUsuario: idMotorista}
			resp, err := enviarRequisicao(req)
			if err != nil {
				fmt.Println("Erro de comunicação:", err)
				continue
			}

			var rotas map[string][]dominio.Trecho
			json.Unmarshal([]byte(resp.DadosJSON), &rotas)

			if len(rotas) == 0 {
				fmt.Println("\nNenhuma rota cadastrada no momento.")
				continue
			}

			fmt.Println("\n--- SUAS ROTAS PUBLICADAS ---")
			for rotaID, trechos := range rotas {
				fmt.Printf("\n[ROTA ID: %s] (%d trecho(s))\n", rotaID, len(trechos))
				for _, t := range trechos {
					fmt.Printf("   * %s -> %s | Saída: %s | Assentos: %d/%d ocupados | %.2f Tokens\n",
						t.Origem, t.Destino, formatarHorario(t.HorarioSaida), t.AssentosOcupados, t.AssentosTotais, t.Valor)
				}
			}

		case "3":
			fmt.Print("\nDigite o ID da Rota que deseja cancelar: ")
			idRota, _ := reader.ReadString('\n')
			idRota = strings.TrimSpace(idRota)

			req := protocolo.Requisicao{TipoAcao: "CANCELAR_ROTA", IDUsuario: idMotorista, IDRota: idRota}
			resp, err := enviarRequisicao(req)
			if err != nil {
				fmt.Println("Erro de comunicação:", err)
				continue
			}
			fmt.Printf("\n[RESPOSTA] %s\n", resp.Mensagem)

		case "4":
			exibirCarteira(idMotorista, "", "")

		case "5":
			fluxoAvaliacao(reader, idMotorista, "Passageiro")

		case "6":
			exibirAuditoriaBlockchain(idMotorista)
		case "7":
			fluxoMigrarReputacao(reader, idMotorista)
		case "8":
			fluxoOcorrencia(reader, idMotorista)
		}
	}
}

// ============================================================================
// MENU DO PASSAGEIRO (BUSCA + RESERVA + RECARGA + CONCLUSÃO + AVALIAÇÃO)
// ============================================================================
func menuPassageiro(reader *bufio.Reader, idPassageiro string) {
	for {
		fmt.Printf("\n--- PASSAGEIRO LOGADO (%s) ---\n", idPassageiro)
		fmt.Println("1 - Buscar e Reservar Itinerário")
		fmt.Println("2 - Minhas Reservas")
		fmt.Println("3 - Concluir Viagem (Liberar Pagamento aos Motoristas)")
		fmt.Println("4 - Cancelar Reserva")
		fmt.Println("5 - Minha Carteira e Reputação (Blockchain)")
		fmt.Println("6 - Recarregar Tokens")
		fmt.Println("7 - Avaliar Motorista")
		fmt.Println("8 - Consultar Reputação Pública de Usuário")
		fmt.Println("9 - Auditar Histórico da Blockchain (Ledger)")
		fmt.Println("10 - Registrar ausência ou denúncia")
		fmt.Println("11 - Migrar reputação para uma nova empresa")
		fmt.Println("0 - Deslogar")
		fmt.Print("Escolha: ")

		op, _ := reader.ReadString('\n')
		op = strings.TrimSpace(op)

		if op == "0" {
			break
		}

		switch op {
		case "1":
			origem := lerTextoValido(reader, "Origem desejada: ")
			destino := lerTextoValido(reader, "Destino desejado: ")
			data := lerDataValida(reader, "Data da Viagem (DD/MM/AAAA): ")

			req := protocolo.Requisicao{
				TipoAcao:    "BUSCAR_ITINERARIO",
				TipoUsuario: "passageiro",
				IDUsuario:   idPassageiro,
				Origem:      origem,
				Destino:     destino,
				Data:        data,
			}

			resp, err := enviarRequisicao(req)
			if err != nil {
				fmt.Println("Erro de comunicação:", err)
				continue
			}

			if !resp.Sucesso || resp.DadosJSON == "" || resp.DadosJSON == "null" {
				fmt.Println("\nNenhum itinerário encontrado para esta rota e data.")
				continue
			}

			var itinerarios []dominio.Itinerario
			json.Unmarshal([]byte(resp.DadosJSON), &itinerarios)

			fmt.Printf("\n--- ITINERÁRIOS DISPONÍVEIS (%d) ---\n", len(itinerarios))
			for i, itin := range itinerarios {
				fmt.Printf("[%d] Valor Total: %.2f Tokens | Vagas Disponíveis: %d\n", i+1, itin.ValorTotal, itin.AssentosDisponivel)
				for _, t := range itin.Trechos {
					fmt.Printf("    -> Trecho: %s para %s | Saída: %s | %.2f Tokens (Motorista: %s | Empresa: %s)\n",
						t.Origem, t.Destino, formatarHorario(t.HorarioSaida), t.Valor, t.MotoristaID, t.EmpresaID)
				}
			}

			fmt.Print("\nDigite o número do itinerário que deseja reservar (ou 0 para cancelar): ")
			escolhaStr, _ := reader.ReadString('\n')
			escolha, _ := strconv.Atoi(strings.TrimSpace(escolhaStr))

			if escolha <= 0 || escolha > len(itinerarios) {
				fmt.Println("Operação cancelada.")
				continue
			}

			itinerarioEscolhido := itinerarios[escolha-1]

			var idsTrechos []string
			var itensTrecho []protocolo.ItemTrechoRequisicao
			for _, t := range itinerarioEscolhido.Trechos {
				idsTrechos = append(idsTrechos, t.ID)
				itensTrecho = append(itensTrecho, protocolo.ItemTrechoRequisicao{
					EmpresaID:      t.EmpresaID,
					TrechoID:       t.ID,
					Quantidade:     1,
					Origem:         t.Origem,
					Destino:        t.Destino,
					Data:           t.Data,
					HorarioSaida:   t.HorarioSaida,
					HorarioChegada: t.HorarioChegada,
					Valor:          t.Valor,
					MotoristaID:    t.MotoristaID,
				})
			}

			reqReserva := protocolo.Requisicao{
				TipoAcao:     "RESERVAR_ITINERARIO",
				IDUsuario:    idPassageiro,
				IDsTrechos:   idsTrechos,
				ItensTrecho:  itensTrecho,
				IDItinerario: itinerarioEscolhido.ID,
			}

			respReserva, err := enviarRequisicao(reqReserva)
			if err != nil {
				fmt.Println("Erro na reserva:", err)
				continue
			}

			fmt.Printf("\n[STATUS DA RESERVA] %s\n", respReserva.Mensagem)

		case "2":
			req := protocolo.Requisicao{TipoAcao: "LISTAR_RESERVAS_PASSAGEIRO", IDUsuario: idPassageiro}
			resp, err := enviarRequisicao(req)
			if err != nil {
				fmt.Println("Erro de comunicação:", err)
				continue
			}

			var reservas []map[string]interface{}
			json.Unmarshal([]byte(resp.DadosJSON), &reservas)

			if len(reservas) == 0 {
				fmt.Println("\nVocê não possui reservas ativas.")
				continue
			}

			fmt.Println("\n--- SUAS RESERVAS ---")
			for _, r := range reservas {
				fmt.Printf("\n[RESERVA ID: %v] - Valor Total: %.2f Tokens\n", r["id_reserva"], r["valor_total"])

				bytesTrechos, _ := json.Marshal(r["trechos"])
				var trechos []dominio.Trecho
				json.Unmarshal(bytesTrechos, &trechos)

				for _, t := range trechos {
					fmt.Printf("   * Trecho: %s para %s | Saída: %s | Motorista: %s (%s)\n",
						t.Origem, t.Destino, formatarHorario(t.HorarioSaida), t.MotoristaID, t.EmpresaID)
				}
			}

		case "3":
			idReserva := lerTextoValido(reader, "\nDigite o ID da Reserva concluída (ex: tx_empresa_a_...): ")
			req := protocolo.Requisicao{
				TipoAcao:  "CONCLUIR_VIAGEM",
				IDUsuario: idPassageiro,
				IDReserva: idReserva,
			}
			resp, err := enviarRequisicao(req)
			if err != nil {
				fmt.Println("Erro de comunicação:", err)
				continue
			}
			fmt.Printf("\n[PAGAMENTO BLOCKCHAIN] %s\n", resp.Mensagem)
			if resp.Sucesso {
				fmt.Printf("-> Hash do Bloco: %s\n", resp.DadosJSON)
			}

		case "4":
			idReserva := lerTextoValido(reader, "\nDigite o ID da Reserva que deseja cancelar: ")
			req := protocolo.Requisicao{
				TipoAcao:  "CANCELAR_RESERVA",
				IDUsuario: idPassageiro,
				IDReserva: idReserva,
			}
			resp, err := enviarRequisicao(req)
			if err != nil {
				fmt.Println("Erro de comunicação:", err)
				continue
			}
			fmt.Printf("\n[STATUS DO CANCELAMENTO] %s\n", resp.Mensagem)

		case "5":
			exibirCarteira(idPassageiro, "", "")

		case "6":
			valor := lerFloatValido(reader, "\nDigite a quantidade de Tokens para recarga: ")
			req := protocolo.Requisicao{
				TipoAcao:  "RECARREGAR_TOKENS",
				IDUsuario: idPassageiro,
				Valor:     valor,
			}
			resp, err := enviarRequisicao(req)
			if err != nil {
				fmt.Println("Erro de comunicação:", err)
				continue
			}
			fmt.Printf("\n[RECARGA BLOCKCHAIN] %s\n", resp.Mensagem)
			if resp.Sucesso {
				fmt.Printf("-> Hash do Bloco: %s\n", resp.DadosJSON)
			}

		case "7":
			fluxoAvaliacao(reader, idPassageiro, "Motorista")

		case "8":
			idAlvo := lerTextoValido(reader, "\nID do Usuário a consultar: ")
			empAlvo := lerTextoValido(reader, "Empresa do Usuário (ex: empresa_a, empresa_b, empresa_c): ")
			exibirCarteira(idPassageiro, empAlvo, idAlvo)

		case "9":
			exibirAuditoriaBlockchain(idPassageiro)

		case "10":
			fluxoOcorrencia(reader, idPassageiro)
		case "11":
			fluxoMigrarReputacao(reader, idPassageiro)
		}
	}
}

func fluxoOcorrencia(reader *bufio.Reader, autorID string) {
	fmt.Println("1 - Registrar ausência após o horário de embarque")
	fmt.Println("2 - Registrar denúncia sobre uma viagem concluída/cancelada")
	eventoNum := lerTextoValido(reader, "Tipo: ")
	evento := "AUSENCIA"
	if eventoNum == "2" {
		evento = "DENUNCIA"
	} else if eventoNum != "1" {
		fmt.Println("Opção inválida.")
		return
	}
	idReserva := lerTextoValido(reader, "ID da reserva: ")
	idAlvo := lerTextoValido(reader, "ID do usuário envolvido: ")
	empresaAlvo := lerTextoValido(reader, "Empresa do usuário (empresa_a, empresa_b ou empresa_c): ")
	resp, err := enviarRequisicao(protocolo.Requisicao{
		TipoAcao: "REGISTRAR_OCORRENCIA", IDUsuario: autorID, IDReserva: idReserva,
		IDAlvo: idAlvo, EmpresaAlvo: empresaAlvo, Evento: evento,
	})
	if err != nil {
		fmt.Println("Erro de comunicação:", err)
		return
	}
	fmt.Printf("\n[LEDGER] %s\n", resp.Mensagem)
}

func fluxoMigrarReputacao(reader *bufio.Reader, autorID string) {
	fmt.Println("Cadastre-se na empresa de destino e informe os dados da nova conta.")
	empresa := lerTextoValido(reader, "Empresa de destino: ")
	usuario := lerTextoValido(reader, "ID da nova conta: ")
	resp, err := enviarRequisicao(protocolo.Requisicao{TipoAcao: "MIGRAR_REPUTACAO", IDUsuario: autorID, EmpresaAlvo: empresa, IDAlvo: usuario})
	if err != nil {
		fmt.Println("Erro de comunicação:", err)
		return
	}
	fmt.Printf("\n[LEDGER] %s\n", resp.Mensagem)
}

// ============================================================================
// FUNÇÕES AUXILIARES DE BLOCKCHAIN (CARTEIRA, AVALIAÇÃO E AUDITORIA)
// ============================================================================
func exibirCarteira(idSolicitante, empresaAlvo, idAlvo string) {
	req := protocolo.Requisicao{
		TipoAcao:    "CONSULTAR_CARTEIRA",
		IDUsuario:   idSolicitante,
		EmpresaAlvo: empresaAlvo,
		IDAlvo:      idAlvo,
	}
	resp, err := enviarRequisicao(req)
	if err != nil {
		fmt.Println("Erro de comunicação:", err)
		return
	}
	if !resp.Sucesso {
		fmt.Printf("\n[ERRO] %s\n", resp.Mensagem)
		return
	}
	var dados map[string]interface{}
	_ = json.Unmarshal([]byte(resp.DadosJSON), &dados)

	fmt.Println("\n========================================")
	fmt.Println("      IDENTIDADE E CARTEIRA DIGITAL     ")
	fmt.Println("========================================")
	fmt.Printf("Usuário ID      : %v\n", dados["usuario_id"])
	fmt.Printf("Chave Pública   : %v\n", dados["chave_publica"])
	fmt.Printf("Saldo Livre     : %.2f Tokens\n", dados["saldo_disponivel"])
	fmt.Printf("Saldo em Escrow : %.2f Tokens\n", dados["saldo_bloqueado"])
	fmt.Printf("Reputação Média : %.2f / 5.00 (%v avaliação(ões))\n", dados["media_reputacao"], dados["total_avaliacoes"])
	fmt.Printf("Ocorrências públicas: %v\n", dados["ocorrencias"])
	fmt.Println("========================================")
}

func fluxoAvaliacao(reader *bufio.Reader, idAutor, papelAlvo string) {
	idAlvo := lerTextoValido(reader, fmt.Sprintf("\nID do %s avaliado: ", papelAlvo))
	empAlvo := lerTextoValido(reader, fmt.Sprintf("Empresa do %s (ex: empresa_a, empresa_b, empresa_c): ", papelAlvo))
	idReserva := lerTextoValido(reader, "ID da Reserva / Viagem vinculada: ")
	nota := lerIntValido(reader, "Nota (1 a 5): ")
	if nota < 1 || nota > 5 {
		fmt.Println("Erro: a nota deve ser entre 1 e 5.")
		return
	}

	req := protocolo.Requisicao{
		TipoAcao:    "AVALIAR_USUARIO",
		IDUsuario:   idAutor,
		IDAlvo:      idAlvo,
		EmpresaAlvo: empAlvo,
		IDReserva:   idReserva,
		Nota:        nota,
	}
	resp, err := enviarRequisicao(req)
	if err != nil {
		fmt.Println("Erro de comunicação:", err)
		return
	}
	fmt.Printf("\n[REPUTAÇÃO BLOCKCHAIN] %s\n", resp.Mensagem)
	if resp.Sucesso {
		fmt.Printf("-> Hash do Bloco: %s\n", resp.DadosJSON)
	}
}

func exibirAuditoriaBlockchain(idSolicitante string) {
	req := protocolo.Requisicao{
		TipoAcao:  "AUDITAR_BLOCKCHAIN",
		IDUsuario: idSolicitante,
	}
	resp, err := enviarRequisicao(req)
	if err != nil {
		fmt.Println("Erro de comunicação:", err)
		return
	}
	fmt.Printf("\n[AUDITORIA] %s\n", resp.Mensagem)
	if !resp.Sucesso {
		return
	}

	var blocos []blockchain.Bloco
	if err := json.Unmarshal([]byte(resp.DadosJSON), &blocos); err != nil {
		return
	}

	for _, b := range blocos {
		fmt.Printf("\n--- BLOCO #%d (Proponente: %s | Votos: %d) ---\n", b.Indice, b.ProponenteID, len(b.AssinaturasValidadores))
		fmt.Printf("  Hash Anterior : %s\n", b.HashAnterior)
		fmt.Printf("  Hash Atual    : %s\n", b.HashAtual)
		fmt.Printf("  Transações (%d):\n", len(b.Transacoes))
		for _, tx := range b.Transacoes {
			fmt.Printf("    * [%s] ID=%s | Valor=%.2f | Nota=%d | Ref=%s\n", tx.Tipo, tx.ID, tx.Valor, tx.Nota, tx.ReferenciaID)
		}
	}
}

// ============================================================================
// FUNÇÕES AUXILIARES DE VALIDAÇÃO
// ============================================================================
func lerTextoValido(reader *bufio.Reader, mensagem string) string {
	for {
		fmt.Print(mensagem)
		texto, _ := reader.ReadString('\n')
		texto = strings.TrimSpace(texto)
		if texto != "" {
			return texto
		}
		fmt.Println("Erro: o campo não pode ficar vazio.")
	}
}

func lerDataValida(reader *bufio.Reader, mensagem string) string {
	for {
		fmt.Print(mensagem)
		entrada, _ := reader.ReadString('\n')
		entrada = strings.TrimSpace(entrada)
		data, err := time.Parse("02/01/2006", entrada)
		if err != nil {
			fmt.Println("Erro: data inválida. Use DD/MM/AAAA.")
			continue
		}
		hoje := time.Now()
		hoje = time.Date(hoje.Year(), hoje.Month(), hoje.Day(), 0, 0, 0, 0, hoje.Location())
		if data.Before(hoje) {
			fmt.Println("Erro: a data não pode ser anterior a hoje.")
			continue
		}
		return entrada
	}
}

func lerHorarioValido(reader *bufio.Reader, mensagem string, minimo int) int {
	for {
		fmt.Print(mensagem)
		entrada, _ := reader.ReadString('\n')
		entrada = strings.ReplaceAll(strings.TrimSpace(entrada), ":", "")
		valor, err := strconv.Atoi(entrada)
		if err != nil || valor < 0 || valor > 2359 || valor%100 >= 60 {
			fmt.Println("Erro: horário inválido. Use HH:MM ou HHMM.")
			continue
		}
		if minimo >= 0 && valor <= minimo {
			fmt.Printf("Erro: horário deve ser posterior a %s.\n", formatarHorario(minimo))
			continue
		}
		return valor
	}
}

func lerIntValido(reader *bufio.Reader, mensagem string) int {
	for {
		fmt.Print(mensagem)
		entrada, _ := reader.ReadString('\n')
		valor, err := strconv.Atoi(strings.TrimSpace(entrada))
		if err != nil || valor < 0 {
			fmt.Println("Erro: digite um número inteiro não negativo.")
			continue
		}
		return valor
	}
}

func lerFloatValido(reader *bufio.Reader, mensagem string) float64 {
	for {
		fmt.Print(mensagem)
		entrada, _ := reader.ReadString('\n')
		entrada = strings.ReplaceAll(strings.TrimSpace(entrada), ",", ".")
		valor, err := strconv.ParseFloat(entrada, 64)
		if err != nil || valor < 0 {
			fmt.Println("Erro: digite um valor não negativo.")
			continue
		}
		return valor
	}
}

func formatarHorario(horario int) string {
	return fmt.Sprintf("%02d:%02d", horario/100, horario%100)
}
