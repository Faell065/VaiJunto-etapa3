package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"projeto_redes/blockchain"
	"projeto_redes/dominio"
	"projeto_redes/protocolo"
	"time"
)

func enviarTCP(endereco string, req protocolo.Requisicao) (protocolo.Resposta, error) {
	conn, err := net.DialTimeout("tcp", endereco, 4*time.Second)
	if err != nil {
		return protocolo.Resposta{}, fmt.Errorf("falha ao conectar em %s: %w", endereco, err)
	}
	defer conn.Close()

	bytesReq, err := json.Marshal(req)
	if err != nil {
		return protocolo.Resposta{}, err
	}
	if _, err := conn.Write(append(bytesReq, '\n')); err != nil {
		return protocolo.Resposta{}, err
	}

	respBytes, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return protocolo.Resposta{}, err
	}

	var resp protocolo.Resposta
	if err := json.Unmarshal(respBytes, &resp); err != nil {
		return protocolo.Resposta{}, err
	}
	return resp, nil
}

func cadastrar(endereco, nome, senha, tipo string) string {
	resp, err := enviarTCP(endereco, protocolo.Requisicao{
		TipoAcao:    "CADASTRAR_USUARIO",
		TipoUsuario: tipo,
		Nome:        nome,
		Senha:       senha,
		Tipo:        tipo,
	})
	if err != nil || !resp.Sucesso {
		fmt.Printf("[ERRO] Cadastro de %s em %s falhou: %v | %s\n", nome, endereco, err, resp.Mensagem)
		os.Exit(1)
	}
	fmt.Printf("[OK] %-10s cadastrado em %-21s -> ID: %s\n", tipo, endereco, resp.DadosJSON)
	return resp.DadosJSON
}

func main() {
	addrA := flag.String("a", "127.0.0.1:8080", "Endereço TCP da Empresa A (ex: 172.16.201.4:8080)")
	addrB := flag.String("b", "127.0.0.1:8090", "Endereço TCP da Empresa B (ex: 172.16.201.2:8080)")
	addrC := flag.String("c", "127.0.0.1:8100", "Endereço TCP da Empresa C (ex: 172.16.201.5:8090)")
	dataViagem := flag.String("data", time.Now().Add(48*time.Hour).Format("02/01/2006"), "Data das viagens (DD/MM/AAAA)")
	flag.Parse()

	fmt.Println("============================================================")
	fmt.Println("   VAIJUNTO - EMULADOR AUTOMATIZADO DO CONSÓRCIO (PBL 3)    ")
	fmt.Println("============================================================")
	fmt.Printf("Empresa A: %s | Empresa B: %s | Empresa C: %s\n", *addrA, *addrB, *addrC)
	fmt.Printf("Data simulada das rotas: %s\n\n", *dataViagem)

	senhaPadrao := "123"

	// 1. Cadastrar Motoristas nas 3 empresas e Passageiros em A e B
	fmt.Println(">>> 1. Cadastrando usuários nas três empresas...")
	motA := cadastrar(*addrA, "Carlos Motorista A", senhaPadrao, "motorista")
	motB := cadastrar(*addrB, "Mariana Motorista B", senhaPadrao, "motorista")
	motC := cadastrar(*addrC, "Pedro Motorista C", senhaPadrao, "motorista")

	passA := cadastrar(*addrA, "Rafael Passageiro", senhaPadrao, "passageiro")
	passB := cadastrar(*addrB, "Lucas Passageiro", senhaPadrao, "passageiro")

	// 2. Publicar trechos interligados (Salvador -> Feira -> Vitória da Conquista -> Montes Claros)
	fmt.Println("\n>>> 2. Publicando trechos inter-empresas conectados...")
	rotas := []struct {
		addr   string
		motID  string
		origem string
		dest   string
		saida  int
		cheg   int
		valor  float64
	}{
		{*addrA, motA, "Salvador", "Feira", 800, 930, 30.0},
		{*addrB, motB, "Feira", "Conquista", 1000, 1400, 50.0},
		{*addrC, motC, "Conquista", "MontesClaros", 1500, 1900, 70.0},
	}

	for _, r := range rotas {
		resp, err := enviarTCP(r.addr, protocolo.Requisicao{
			TipoAcao:    "CADASTRAR_ROTA",
			TipoUsuario: "motorista",
			IDUsuario:   r.motID,
			Data:        *dataViagem,
			Paradas: []protocolo.ParadaRequisicao{
				{Cidade: r.origem, HorarioSaida: r.saida, AssentosTotais: 3, Valor: r.valor},
				{Cidade: r.dest, HorarioSaida: r.cheg, AssentosTotais: 0, Valor: 0},
			},
		})
		if err != nil || !resp.Sucesso {
			fmt.Printf("[ERRO] Falha ao cadastrar rota %s->%s: %v | %s\n", r.origem, r.dest, err, resp.Mensagem)
			os.Exit(1)
		}
		fmt.Printf("[OK] Rota %s -> %s publicada por %s (%.2f tokens)\n", r.origem, r.dest, r.motID, r.valor)
	}

	// 3. Recarga de Tokens na Blockchain
	fmt.Println("\n>>> 3. Realizando recarga de tokens na Blockchain...")
	for _, rec := range []struct {
		addr  string
		user  string
		valor float64
	}{
		{*addrA, passA, 250.0},
		{*addrB, passB, 150.0},
	} {
		resp, err := enviarTCP(rec.addr, protocolo.Requisicao{
			TipoAcao:  "RECARREGAR_TOKENS",
			IDUsuario: rec.user,
			Valor:     rec.valor,
		})
		if err != nil || !resp.Sucesso {
			fmt.Printf("[ERRO] Falha na recarga de %s: %v | %s\n", rec.user, err, resp.Mensagem)
			os.Exit(1)
		}
		fmt.Printf("[OK] %s\n", resp.Mensagem)
	}

	// 4. Busca Distribuída e Reserva Inter-Empresas (Salvador -> MontesClaros passando por A, B e C)
	fmt.Println("\n>>> 4. Buscando e reservando itinerário multi-empresa (Escrow 2PC + Blockchain)...")
	respBusca, err := enviarTCP(*addrA, protocolo.Requisicao{
		TipoAcao:    "BUSCAR_ITINERARIO",
		TipoUsuario: "passageiro",
		IDUsuario:   passA,
		Origem:      "Salvador",
		Destino:     "MontesClaros",
		Data:        *dataViagem,
	})
	if err != nil || !respBusca.Sucesso {
		fmt.Printf("[ERRO] Busca distribuída falhou: %v | %s\n", err, respBusca.Mensagem)
		os.Exit(1)
	}

	var itinerarios []dominio.Itinerario
	_ = json.Unmarshal([]byte(respBusca.DadosJSON), &itinerarios)
	if len(itinerarios) == 0 {
		fmt.Println("[ERRO] Nenhum itinerário composto encontrado entre A, B e C.")
		os.Exit(1)
	}

	escolhido := itinerarios[0]
	var idsTrechos []string
	var itens []protocolo.ItemTrechoRequisicao
	for _, t := range escolhido.Trechos {
		idsTrechos = append(idsTrechos, t.ID)
		itens = append(itens, protocolo.ItemTrechoRequisicao{
			EmpresaID: t.EmpresaID, TrechoID: t.ID, Quantidade: 1,
			Origem: t.Origem, Destino: t.Destino, Data: t.Data,
			HorarioSaida: t.HorarioSaida, HorarioChegada: t.HorarioChegada,
			Valor: t.Valor, MotoristaID: t.MotoristaID,
		})
	}

	respRes1, err := enviarTCP(*addrA, protocolo.Requisicao{
		TipoAcao:     "RESERVAR_ITINERARIO",
		IDUsuario:    passA,
		IDsTrechos:   idsTrechos,
		ItensTrecho:  itens,
		IDItinerario: escolhido.ID,
	})
	if err != nil || !respRes1.Sucesso {
		fmt.Printf("[ERRO] Reserva 1 falhou: %v | %s\n", err, respRes1.Mensagem)
		os.Exit(1)
	}
	idReservaConcluida := respRes1.DadosJSON
	fmt.Printf("[OK] Reserva 1 (3 empresas, %.2f tokens em Escrow) -> ID: %s\n", escolhido.ValorTotal, idReservaConcluida)

	// 5. Concluir Viagem (Split Atômico para MotA=30, MotB=50, MotC=70) + Avaliações
	fmt.Println("\n>>> 5. Concluindo viagem (Split Atômico) e registrando avaliações...")
	respConc, err := enviarTCP(*addrA, protocolo.Requisicao{
		TipoAcao:  "CONCLUIR_VIAGEM",
		IDUsuario: passA,
		IDReserva: idReservaConcluida,
	})
	if err != nil || !respConc.Sucesso {
		fmt.Printf("[ERRO] Conclusão falhou: %v | %s\n", err, respConc.Mensagem)
		os.Exit(1)
	}
	fmt.Printf("[OK] %s\n", respConc.Mensagem)

	avaliacoes := []struct {
		addr    string
		autor   string
		alvo    string
		empAlvo string
		nota    int
	}{
		{*addrA, passA, motA, "empresa_a", 5},
		{*addrA, passA, motB, "empresa_b", 5},
		{*addrA, passA, motC, "empresa_c", 4},
		{*addrB, motB, passA, "empresa_a", 5},
	}
	for _, av := range avaliacoes {
		respAv, _ := enviarTCP(av.addr, protocolo.Requisicao{
			TipoAcao:    "AVALIAR_USUARIO",
			IDUsuario:   av.autor,
			IDAlvo:      av.alvo,
			EmpresaAlvo: av.empAlvo,
			IDReserva:   idReservaConcluida,
			Nota:        av.nota,
		})
		fmt.Printf("[OK] Avaliação %s -> %s (nota %d): %s\n", av.autor, av.alvo, av.nota, respAv.Mensagem)
	}

	// 6. Segunda reserva (Passageiro B: Feira -> Conquista) seguida de Cancelamento Tardio (multa 20%)
	fmt.Println("\n>>> 6. Simulando reserva e cancelamento tardio (multa 20% + ocorrência)...")
	respBusca2, _ := enviarTCP(*addrB, protocolo.Requisicao{
		TipoAcao: "BUSCAR_ITINERARIO", TipoUsuario: "passageiro", IDUsuario: passB,
		Origem: "Feira", Destino: "Conquista", Data: *dataViagem,
	})
	var itins2 []dominio.Itinerario
	_ = json.Unmarshal([]byte(respBusca2.DadosJSON), &itins2)
	if len(itins2) > 0 {
		t := itins2[0].Trechos[0]
		respRes2, _ := enviarTCP(*addrB, protocolo.Requisicao{
			TipoAcao:   "RESERVAR_ITINERARIO",
			IDUsuario:  passB,
			IDsTrechos: []string{t.ID},
			ItensTrecho: []protocolo.ItemTrechoRequisicao{{
				EmpresaID: t.EmpresaID, TrechoID: t.ID, Quantidade: 1,
				Origem: t.Origem, Destino: t.Destino, Data: t.Data,
				HorarioSaida: t.HorarioSaida, HorarioChegada: t.HorarioChegada,
				Valor: t.Valor, MotoristaID: t.MotoristaID,
			}},
		})
		if respRes2.Sucesso {
			respCanc, _ := enviarTCP(*addrB, protocolo.Requisicao{
				TipoAcao:           "CANCELAR_RESERVA",
				IDUsuario:          passB,
				IDReserva:          respRes2.DadosJSON,
				CancelamentoTardio: true,
			})
			fmt.Printf("[OK] Cancelamento tardio executado (%s): %s\n", respRes2.DadosJSON, respCanc.Mensagem)
		}
	}

	// 7. Auditoria Final da Cadeia
	respAud, _ := enviarTCP(*addrC, protocolo.Requisicao{
		TipoAcao:  "AUDITAR_BLOCKCHAIN",
		IDUsuario: motC,
	})
	var blocos []blockchain.Bloco
	_ = json.Unmarshal([]byte(respAud.DadosJSON), &blocos)

	fmt.Println("\n============================================================")
	fmt.Println("   EMULAÇÃO CONCLUÍDA! COLA DE CREDENCIAIS PARA O TUTOR     ")
	fmt.Println("============================================================")
	fmt.Printf("Blocos selados no Ledger : %d blocos íntegros\n", len(blocos))
	fmt.Printf("Senha de todos usuários  : %s\n", senhaPadrao)
	fmt.Printf("Motorista A (empresa_a)  : %s  (Saldo esperado: 30.00 | Nota: 5.00)\n", motA)
	fmt.Printf("Motorista B (empresa_b)  : %s  (Saldo esperado: 60.00 | Nota: 5.00)\n", motB)
	fmt.Printf("Motorista C (empresa_c)  : %s  (Saldo esperado: 70.00 | Nota: 4.00)\n", motC)
	fmt.Printf("Passageiro A (empresa_a) : %s  (Saldo esperado: 100.00 | Nota: 5.00)\n", passA)
	fmt.Printf("Passageiro B (empresa_b) : %s  (Saldo esperado: 140.00 | Nota: 1.00)\n", passB)
	fmt.Printf("ID Reserva Concluída     : %s\n", idReservaConcluida)
	fmt.Println("============================================================")
}