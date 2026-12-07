package servidor

import (
	"encoding/json"
	"fmt"
	"net/http"
	"projeto_redes/blockchain"
	"projeto_redes/dominio"
	"strings"
	"time"
)

// RespostaChaveUsuario trafega no endpoint REST de descoberta de identidade pública entre empresas.
type RespostaChaveUsuario struct {
	UsuarioID    string `json:"usuario_id"`
	EmpresaID    string `json:"empresa_id"`
	ChavePublica string `json:"chave_publica"`
}

// obterChavePublicaUsuario resolve a chave pública Ed25519 de um usuário local ou de outra empresa do consórcio.
func (s *Servidor) obterChavePublicaUsuario(empresaID, usuarioID string) (string, error) {
	if empresaID == "" || empresaID == s.Configuracao.Empresa.ID {
		u, ok := s.Gerenciador.ObterUsuario(usuarioID)
		if !ok || u.ChavePublica == "" {
			return "", fmt.Errorf("usuário %s não encontrado localmente ou sem carteira", usuarioID)
		}
		return u.ChavePublica, nil
	}

	cliente := NovoClienteREST(s.Configuracao.Empresa.ID, s.Configuracao.ChaveHMAC, 1500*time.Millisecond)
	for _, par := range s.Configuracao.Pares {
		if par.ID == empresaID {
			status, body, err := cliente.Chamar(
				http.MethodGet,
				strings.TrimRight(par.URL, "/")+"/api/v1/usuarios/"+usuarioID+"/chave",
				"pubkey-"+empresaID+"-"+usuarioID,
				nil,
			)
			if err != nil || status != http.StatusOK {
				return "", fmt.Errorf("falha ao consultar chave pública de %s na %s", usuarioID, empresaID)
			}
			var resp RespostaChaveUsuario
			if err := json.Unmarshal(body, &resp); err != nil || resp.ChavePublica == "" {
				return "", fmt.Errorf("resposta de chave pública inválida de %s", empresaID)
			}
			return resp.ChavePublica, nil
		}
	}
	return "", fmt.Errorf("empresa %s não configurada nos pares", empresaID)
}

// RecarregarTokensPassageiro emite tokens na Blockchain para a carteira do passageiro.
func (s *Servidor) RecarregarTokensPassageiro(passageiroID string, valor float64) (blockchain.Bloco, error) {
	if s.Consenso == nil {
		return blockchain.Bloco{}, fmt.Errorf("blockchain não inicializada")
	}
	if valor <= 0 {
		return blockchain.Bloco{}, fmt.Errorf("valor de recarga deve ser maior que zero")
	}
	usuario, ok := s.Gerenciador.ObterUsuario(passageiroID)
	if !ok || usuario.ChavePublica == "" {
		return blockchain.Bloco{}, fmt.Errorf("passageiro não encontrado")
	}

	tx := blockchain.Transacao{
		ID:           fmt.Sprintf("tx_rec_%d", time.Now().UnixNano()),
		Tipo:         blockchain.TxRecarga,
		Timestamp:    time.Now().Unix(),
		Remetente:    s.Configuracao.Empresa.ChavePublica,
		Destinatario: usuario.ChavePublica,
		Valor:        valor,
	}
	if err := blockchain.AssinarTransacao(&tx, s.Configuracao.ChavePrivada); err != nil {
		return blockchain.Bloco{}, err
	}

	return s.ProporBlocoConsorcio([]blockchain.Transacao{tx})
}

// RegistrarEscrowReserva bloqueia os tokens do passageiro na Blockchain antes de efetivar o Commit das vagas.
func (s *Servidor) RegistrarEscrowReserva(txID, passageiroID string, valorTotal float64) error {
	if s.Consenso == nil || valorTotal <= 0 {
		return nil // Retrocompatível com testes sem blockchain ou trechos gratuitos
	}
	usuario, ok := s.Gerenciador.ObterUsuario(passageiroID)
	if !ok || usuario.ChavePrivada == "" {
		return nil // Retrocompatível com IDs sintéticos usados nos testes antigos do PBL 2
	}

	tx := blockchain.Transacao{
		ID:           fmt.Sprintf("tx_escrow_%s", txID),
		Tipo:         blockchain.TxReservaEscrow,
		Timestamp:    time.Now().Unix(),
		Remetente:    usuario.ChavePublica,
		Destinatario: s.Configuracao.Empresa.ChavePublica,
		Valor:        valorTotal,
		ReferenciaID: txID,
	}
	if err := blockchain.AssinarTransacao(&tx, usuario.ChavePrivada); err != nil {
		return err
	}

	_, err := s.ProporBlocoConsorcio([]blockchain.Transacao{tx})
	return err
}

// ConcluirViagemEDistribuirPagamento libera o Escrow da reserva e realiza o split atômico
// para todos os motoristas envolvidos (inclusive de outras empresas) em um único bloco.
func (s *Servidor) ConcluirViagemEDistribuirPagamento(passageiroID, reservaID string) (blockchain.Bloco, error) {
	if s.Consenso == nil {
		return blockchain.Bloco{}, fmt.Errorf("blockchain não inicializada")
	}
	reserva, existe := s.Gerenciador.ObterReserva(reservaID)
	if !existe || reserva.PassageiroID != passageiroID {
		return blockchain.Bloco{}, fmt.Errorf("reserva não encontrada ou não pertence ao passageiro")
	}
	if reserva.StatusViagem == "CONCLUIDA" {
		return blockchain.Bloco{}, fmt.Errorf("esta viagem já foi concluída anteriormente")
	}
	if reserva.StatusViagem == "CANCELADA" {
		return blockchain.Bloco{}, fmt.Errorf("esta viagem já foi cancelada")
	}

	passageiro, ok := s.Gerenciador.ObterUsuario(passageiroID)
	if !ok || passageiro.ChavePrivada == "" {
		return blockchain.Bloco{}, fmt.Errorf("carteira do passageiro não encontrada")
	}

	var transacoesSplit []blockchain.Transacao
	var somaSplit float64

	for i, t := range reserva.Trechos {
		if t.Valor <= 0 {
			continue
		}
		pubMotorista, err := s.obterChavePublicaUsuario(t.EmpresaID, t.MotoristaID)
		if err != nil {
			return blockchain.Bloco{}, fmt.Errorf("erro ao localizar motorista %s (%s): %w", t.MotoristaID, t.EmpresaID, err)
		}

		txPay := blockchain.Transacao{
			ID:           fmt.Sprintf("tx_split_%s_%d", reservaID, i),
			Tipo:         blockchain.TxLiberarPagamento,
			Timestamp:    time.Now().Unix(),
			Remetente:    passageiro.ChavePublica,
			Destinatario: pubMotorista,
			Valor:        t.Valor,
			ReferenciaID: reservaID,
		}
		if err := blockchain.AssinarTransacao(&txPay, passageiro.ChavePrivada); err != nil {
			return blockchain.Bloco{}, err
		}
		transacoesSplit = append(transacoesSplit, txPay)
		somaSplit += t.Valor
	}

	if len(transacoesSplit) == 0 {
		_ = s.Gerenciador.AtualizarEscrowEStatusReserva(reservaID, 0, "CONCLUIDA")
		return blockchain.Bloco{}, nil
	}

	if reserva.ValorEscrow > 0 && somaSplit > reserva.ValorEscrow+0.001 {
		return blockchain.Bloco{}, fmt.Errorf("soma do split (%.2f) excede o escrow retido (%.2f)", somaSplit, reserva.ValorEscrow)
	}

	bloco, err := s.ProporBlocoConsorcio(transacoesSplit)
	if err != nil {
		return blockchain.Bloco{}, err
	}

	_ = s.Gerenciador.AtualizarEscrowEStatusReserva(reservaID, 0, "CONCLUIDA")
	return bloco, nil
}

// isCancelamentoTardio verifica se a viagem ocorre hoje e falta menos de 2h (200 unidades HHMM) para a partida,
// ou se a flag explícita foi ativada na requisição.
func isCancelamentoTardio(reserva dominio.Reserva, flagExplicita bool) bool {
	if flagExplicita {
		return true
	}
	if len(reserva.Trechos) == 0 {
		return false
	}
	primeiro := reserva.Trechos[0]
	hoje := time.Now().Format("02/01/2006")
	if primeiro.Data == hoje {
		agoraHHMM := time.Now().Hour()*100 + time.Now().Minute()
		if primeiro.HorarioSaida-agoraHHMM < 200 {
			return true
		}
	}
	return false
}

// ProcessarCancelamentoNaBlockchain aplica as regras do consórcio:
// - Cancelamento pelo motorista ou dentro do prazo: estorno integral (100%).
// - Cancelamento tardio pelo passageiro: multa de 20% repassada aos motoristas + 80% devolvido + registro de ocorrência.
func (s *Servidor) ProcessarCancelamentoNaBlockchain(reserva dominio.Reserva, peloMotorista bool, flagTardio bool) error {
	if s.Consenso == nil || reserva.ValorEscrow <= 0 {
		return nil
	}
	passageiro, ok := s.Gerenciador.ObterUsuario(reserva.PassageiroID)
	if !ok || passageiro.ChavePrivada == "" {
		return nil
	}

	var txs []blockchain.Transacao
	tardio := !peloMotorista && isCancelamentoTardio(reserva, flagTardio)

	if !tardio {
		// Estorno integral (100%)
		txEstorno := blockchain.Transacao{
			ID:           fmt.Sprintf("tx_estorno_%s", reserva.ID),
			Tipo:         blockchain.TxCancelamento,
			Timestamp:    time.Now().Unix(),
			Remetente:    passageiro.ChavePublica,
			Destinatario: passageiro.ChavePublica,
			Valor:        reserva.ValorEscrow,
			ReferenciaID: reserva.ID,
		}
		_ = blockchain.AssinarTransacao(&txEstorno, passageiro.ChavePrivada)
		txs = append(txs, txEstorno)
	} else {
		// Regra do Consórcio: 20% de retenção para os motoristas e 80% devolvido ao passageiro
		taxaRetencao := 0.20
		valorDevolvido := reserva.ValorEscrow * (1.0 - taxaRetencao)

		if valorDevolvido > 0 {
			txEstorno := blockchain.Transacao{
				ID:           fmt.Sprintf("tx_estorno_parcial_%s", reserva.ID),
				Tipo:         blockchain.TxCancelamento,
				Timestamp:    time.Now().Unix(),
				Remetente:    passageiro.ChavePublica,
				Destinatario: passageiro.ChavePublica,
				Valor:        valorDevolvido,
				ReferenciaID: reserva.ID,
			}
			_ = blockchain.AssinarTransacao(&txEstorno, passageiro.ChavePrivada)
			txs = append(txs, txEstorno)
		}

		for i, t := range reserva.Trechos {
			multaTrecho := t.Valor * taxaRetencao
			if multaTrecho <= 0 {
				continue
			}
			pubMot, err := s.obterChavePublicaUsuario(t.EmpresaID, t.MotoristaID)
			if err != nil {
				continue
			}
			txMulta := blockchain.Transacao{
				ID:           fmt.Sprintf("tx_multa_%s_%d", reserva.ID, i),
				Tipo:         blockchain.TxLiberarPagamento,
				Timestamp:    time.Now().Unix(),
				Remetente:    passageiro.ChavePublica,
				Destinatario: pubMot,
				Valor:        multaTrecho,
				ReferenciaID: reserva.ID,
			}
			_ = blockchain.AssinarTransacao(&txMulta, passageiro.ChavePrivada)
			txs = append(txs, txMulta)
		}

		// Registra ocorrência reputacional (nota 1) vinculada ao passageiro por cancelamento tardio
		txOcorrencia := blockchain.Transacao{
			ID:           fmt.Sprintf("tx_ocorr_%s", reserva.ID),
			Tipo:         blockchain.TxAvaliacao,
			Timestamp:    time.Now().Unix(),
			Remetente:    s.Configuracao.Empresa.ChavePublica,
			Destinatario: passageiro.ChavePublica,
			Nota:         1,
			ReferenciaID: reserva.ID + ":cancelamento_tardio",
		}
		_ = blockchain.AssinarTransacao(&txOcorrencia, s.Configuracao.ChavePrivada)
		txs = append(txs, txOcorrencia)
	}

	if len(txs) > 0 {
		_, err := s.ProporBlocoConsorcio(txs)
		return err
	}
	return nil
}

// AvaliarUsuarioNaBlockchain registra uma avaliação pública e imutável (1 a 5) vinculada à identidade do alvo.
func (s *Servidor) AvaliarUsuarioNaBlockchain(autorID, empresaAlvo, alvoID, referenciaID string, nota int) (blockchain.Bloco, error) {
	if s.Consenso == nil {
		return blockchain.Bloco{}, fmt.Errorf("blockchain não inicializada")
	}
	autor, ok := s.Gerenciador.ObterUsuario(autorID)
	if !ok || autor.ChavePrivada == "" {
		return blockchain.Bloco{}, fmt.Errorf("autor da avaliação não encontrado")
	}
	pubAlvo, err := s.obterChavePublicaUsuario(empresaAlvo, alvoID)
	if err != nil {
		return blockchain.Bloco{}, err
	}

	tx := blockchain.Transacao{
		ID:           fmt.Sprintf("tx_aval_%d", time.Now().UnixNano()),
		Tipo:         blockchain.TxAvaliacao,
		Timestamp:    time.Now().Unix(),
		Remetente:    autor.ChavePublica,
		Destinatario: pubAlvo,
		Nota:         nota,
		ReferenciaID: referenciaID,
	}
	if err := blockchain.AssinarTransacao(&tx, autor.ChavePrivada); err != nil {
		return blockchain.Bloco{}, err
	}

	return s.ProporBlocoConsorcio([]blockchain.Transacao{tx})
}