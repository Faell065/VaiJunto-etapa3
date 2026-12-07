package blockchain

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

// NovaBlockchain inicializa a cadeia carregando do disco ou criando o Bloco Gênesis.
func NovaBlockchain(caminhoArquivo string) (*Blockchain, error) {
	bc := &Blockchain{
		Blocos:         make([]Bloco, 0),
		CaminhoArquivo: caminhoArquivo,
	}

	if _, err := os.Stat(caminhoArquivo); os.IsNotExist(err) {
		genesis := criarBlocoGenesis()
		bc.Blocos = append(bc.Blocos, genesis)
		if err := bc.salvarSemTrava(); err != nil {
			return nil, fmt.Errorf("erro ao salvar bloco genesis: %w", err)
		}
		return bc, nil
	}

	if err := bc.CarregarDoDisco(); err != nil {
		return nil, err
	}

	return bc, nil
}

// criarBlocoGenesis gera o Bloco 0 determinístico e idêntico para todas as empresas do consórcio.
func criarBlocoGenesis() Bloco {
	genesis := Bloco{
		Indice:                 0,
		Timestamp:              1700000000, // Timestamp fixo para garantir hash idêntico em todos os nós
		Transacoes:             []Transacao{},
		HashAnterior:           "0000000000000000000000000000000000000000000000000000000000000000",
		ProponenteID:           "CONSORCIO_VAIJUNTO",
		AssinaturasValidadores: make(map[string]string),
	}
	hash, _ := CalcularHashBloco(genesis)
	genesis.HashAtual = hash
	return genesis
}

// ObterUltimoBloco retorna o topo atual da cadeia com leitura segura (RLock).
func (bc *Blockchain) ObterUltimoBloco() Bloco {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.Blocos[len(bc.Blocos)-1]
}

// ObterTodosBlocos retorna uma cópia segura e isolada da cadeia para auditoria ou sincronização.
func (bc *Blockchain) ObterTodosBlocos() []Bloco {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	copia := make([]Bloco, len(bc.Blocos))
	for i, b := range bc.Blocos {
		copia[i] = clonarBloco(b)
	}
	return copia
}

// clonarBloco cria uma cópia profunda (deep copy) do bloco, isolando slices e mapas na memória.
func clonarBloco(b Bloco) Bloco {
	copia := b
	if b.Transacoes != nil {
		copia.Transacoes = make([]Transacao, len(b.Transacoes))
		copy(copia.Transacoes, b.Transacoes)
	}
	if b.AssinaturasValidadores != nil {
		copia.AssinaturasValidadores = make(map[string]string, len(b.AssinaturasValidadores))
		for k, v := range b.AssinaturasValidadores {
			copia.AssinaturasValidadores[k] = v
		}
	}
	return copia
}

// ValidarBloco verifica integridade matemática, assinaturas dos usuários e quórum do consórcio.
func ValidarBloco(bloco Bloco, anterior Bloco, chavesEmpresas map[string]string, quorumMinimo int) error {
	// 1. Verifica sequência numérica
	if bloco.Indice != anterior.Indice+1 {
		return fmt.Errorf("índice inválido: esperado %d, obtido %d", anterior.Indice+1, bloco.Indice)
	}

	// 2. Verifica encadeamento criptográfico com o bloco anterior
	if bloco.HashAnterior != anterior.HashAtual {
		return fmt.Errorf("quebra de corrente no bloco %d: hash_anterior não bate", bloco.Indice)
	}

	// 3. Recalcula o SHA-256 para detectar qualquer adulteração no conteúdo do bloco
	hashCalculado, err := CalcularHashBloco(bloco)
	if err != nil {
		return fmt.Errorf("erro ao calcular hash do bloco %d: %w", bloco.Indice, err)
	}
	if hashCalculado != bloco.HashAtual {
		return fmt.Errorf("fraude detectada no bloco %d: hash_atual adulterado", bloco.Indice)
	}
	chaveProponente, proponenteConhecido := chavesEmpresas[bloco.ProponenteID]
	assinaturaProponente := bloco.AssinaturasValidadores[bloco.ProponenteID]
	if !proponenteConhecido || !VerificarAssinaturaBloco(bloco.HashAtual, chaveProponente, assinaturaProponente) {
		return fmt.Errorf("bloco %d sem assinatura válida do proponente", bloco.Indice)
	}

	// 4. Verifica a assinatura Ed25519 de cada transação interna
	for _, tx := range bloco.Transacoes {
		if !VerificarAssinaturaTransacao(tx) {
			return fmt.Errorf("transação %s possui assinatura Ed25519 inválida", tx.ID)
		}
		if !ChavePublicaValida(tx.Destinatario) {
			return fmt.Errorf("transação %s possui destinatário inválido", tx.ID)
		}
		if tx.Tipo == TxRecarga {
			emissorAutorizado := false
			for _, chave := range chavesEmpresas {
				if tx.Remetente == chave {
					emissorAutorizado = true
					break
				}
			}
			if !emissorAutorizado {
				return fmt.Errorf("transação %s: emissor não autorizado para criar tokens", tx.ID)
			}
		}
	}

	// 5. Verifica se o bloco obteve o Quórum mínimo de assinaturas das empresas do consórcio
	votosValidos := 0
	for empresaID, assinatura := range bloco.AssinaturasValidadores {
		pubEmpresa, existe := chavesEmpresas[empresaID]
		if existe && VerificarAssinaturaBloco(bloco.HashAtual, pubEmpresa, assinatura) {
			votosValidos++
		}
	}

	if votosValidos < quorumMinimo {
		return fmt.Errorf("bloco %d sem quórum suficiente: %d/%d votos válidos", bloco.Indice, votosValidos, quorumMinimo)
	}

	return nil
}

// ValidarCadeiaCompleta audita toda a blockchain desde o Bloco Gênesis.
func ValidarCadeiaCompleta(blocos []Bloco, chavesEmpresas map[string]string, quorumMinimo int) error {
	if len(blocos) == 0 {
		return fmt.Errorf("cadeia vazia")
	}

	genesisEsperado := criarBlocoGenesis()
	if blocos[0].HashAtual != genesisEsperado.HashAtual {
		return fmt.Errorf("bloco gênesis adulterado ou incompatível")
	}
	estado := novoEstadoConsorcio()

	for i := 1; i < len(blocos); i++ {
		if err := ValidarBloco(blocos[i], blocos[i-1], chavesEmpresas, quorumMinimo); err != nil {
			return err
		}
		if err := aplicarTransacoesValidadas(estado, blocos[i].Transacoes, chavesEmpresas); err != nil {
			return fmt.Errorf("regras do ledger violadas no bloco %d: %w", blocos[i].Indice, err)
		}
	}

	return nil
}

// AdicionarBloco valida e anexa um novo bloco consensuado ao Ledger local e persiste no disco.
func (bc *Blockchain) AdicionarBloco(novoBloco Bloco, chavesEmpresas map[string]string, quorumMinimo int) error {
	bc.mu.Lock()
	defer bc.mu.Unlock()

	blocos := make([]Bloco, 0, len(bc.Blocos)+1)
	blocos = append(blocos, bc.Blocos...)
	blocos = append(blocos, clonarBloco(novoBloco))
	if err := ValidarCadeiaCompleta(blocos, chavesEmpresas, quorumMinimo); err != nil {
		return err
	}

	bc.Blocos = append(bc.Blocos, clonarBloco(novoBloco))
	return bc.salvarSemTrava()
}

func aplicarTransacoesValidadas(estado *EstadoConsorcio, transacoes []Transacao, chavesEmpresas map[string]string) error {
	for _, tx := range transacoes {
		if !VerificarAssinaturaTransacao(tx) {
			return fmt.Errorf("assinatura inválida na transação %s", tx.ID)
		}
		if tx.Tipo == TxRecarga {
			permitido := false
			for _, chave := range chavesEmpresas {
				if tx.Remetente == chave {
					permitido = true
					break
				}
			}
			if !permitido {
				return fmt.Errorf("emissor não autorizado na transação %s", tx.ID)
			}
		}
		if math.IsNaN(tx.Valor) || math.IsInf(tx.Valor, 0) {
			return fmt.Errorf("valor inválido na transação %s", tx.ID)
		}
		if err := estado.aplicarTransacaoNoEstado(tx); err != nil {
			return err
		}
	}
	return nil
}

// SubstituirCadeiaSeValida permite que um nó corrompido ou atrasado se recupere usando a cadeia da maioria.
func (bc *Blockchain) SubstituirCadeiaSeValida(novaCadeia []Bloco, chavesEmpresas map[string]string, quorumMinimo int) error {
	if err := ValidarCadeiaCompleta(novaCadeia, chavesEmpresas, quorumMinimo); err != nil {
		return fmt.Errorf("cadeia recebida rejeitada na auditoria: %w", err)
	}

	bc.mu.Lock()
	defer bc.mu.Unlock()

	if len(novaCadeia) <= len(bc.Blocos) {
		return nil // A cadeia local já está atualizada
	}

	bc.Blocos = novaCadeia
	return bc.salvarSemTrava()
}

// CarregarDoDisco lê o arquivo JSON do Ledger local.
func (bc *Blockchain) CarregarDoDisco() error {
	bc.mu.Lock()
	defer bc.mu.Unlock()

	dados, err := os.ReadFile(bc.CaminhoArquivo)
	if err != nil {
		return err
	}

	return json.Unmarshal(dados, &bc.Blocos)
}

func (bc *Blockchain) salvarSemTrava() error {
	if err := os.MkdirAll(filepath.Dir(bc.CaminhoArquivo), 0755); err != nil {
		return err
	}

	dados, err := json.MarshalIndent(bc.Blocos, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(bc.CaminhoArquivo, dados, 0644)
}
