package blockchain

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// GerarParDeChaves cria uma nova identidade criptográfica Ed25519 (Pública e Privada em Hex).
func GerarParDeChaves() (string, string, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("erro ao gerar chaves ed25519: %w", err)
	}
	return hex.EncodeToString(pub), hex.EncodeToString(priv), nil
}

// ChavePublicaDaPrivada deriva a chave pública Ed25519 correspondente a uma chave privada hexadecimal.
func ChavePublicaDaPrivada(chavePrivadaHex string) (string, error) {
	privBytes, err := hex.DecodeString(chavePrivadaHex)
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		return "", fmt.Errorf("chave privada inválida")
	}
	pub := ed25519.PrivateKey(privBytes).Public().(ed25519.PublicKey)
	return hex.EncodeToString(pub), nil
}

// ChavePublicaValida confirma que o texto é uma chave pública Ed25519 hexadecimal.
func ChavePublicaValida(chavePublicaHex string) bool {
	pubBytes, err := hex.DecodeString(chavePublicaHex)
	return err == nil && len(pubBytes) == ed25519.PublicKeySize
}

// CalcularHashSHA256 gera o resumo hexadecimal de 64 caracteres de qualquer slice de bytes.
func CalcularHashSHA256(dados []byte) string {
	hash := sha256.Sum256(dados)
	return hex.EncodeToString(hash[:])
}

// SerializarTransacaoParaAssinatura monta o payload canônico da transação (sem a assinatura)
// para que tanto quem assina quanto quem verifica gerem exatamente os mesmos bytes.
func SerializarTransacaoParaAssinatura(tx Transacao) ([]byte, error) {
	copia := tx
	copia.Assinatura = "" // Zera o campo assinatura antes de serializar
	return json.Marshal(copia)
}

// AssinarTransacao utiliza a chave privada Ed25519 do remetente para assinar a transação.
func AssinarTransacao(tx *Transacao, chavePrivadaHex string) error {
	privBytes, err := hex.DecodeString(chavePrivadaHex)
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		return fmt.Errorf("chave privada inválida")
	}

	payload, err := SerializarTransacaoParaAssinatura(*tx)
	if err != nil {
		return err
	}

	assinatura := ed25519.Sign(ed25519.PrivateKey(privBytes), payload)
	tx.Assinatura = hex.EncodeToString(assinatura)
	return nil
}

// VerificarAssinaturaTransacao valida se a assinatura pertence à chave pública do remetente.
func VerificarAssinaturaTransacao(tx Transacao) bool {
	pubBytes, err := hex.DecodeString(tx.Remetente)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return false
	}

	sigBytes, err := hex.DecodeString(tx.Assinatura)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return false
	}

	payload, err := SerializarTransacaoParaAssinatura(tx)
	if err != nil {
		return false
	}

	return ed25519.Verify(ed25519.PublicKey(pubBytes), payload, sigBytes)
}

// CalcularHashBloco calcula o SHA-256 do bloco excluindo HashAtual e AssinaturasValidadores.
func CalcularHashBloco(b Bloco) (string, error) {
	// Estrutura auxiliar garante que apenas os dados imutáveis do bloco entrem no hash
	type blocoParaHash struct {
		Indice       uint64      `json:"indice"`
		Timestamp    int64       `json:"timestamp"`
		Transacoes   []Transacao `json:"transacoes"`
		HashAnterior string      `json:"hash_anterior"`
		ProponenteID string      `json:"proponente_id"`
	}

	dados := blocoParaHash{
		Indice:       b.Indice,
		Timestamp:    b.Timestamp,
		Transacoes:   b.Transacoes,
		HashAnterior: b.HashAnterior,
		ProponenteID: b.ProponenteID,
	}

	bytesSerializados, err := json.Marshal(dados)
	if err != nil {
		return "", err
	}

	return CalcularHashSHA256(bytesSerializados), nil
}

// AssinarHashBloco permite que um servidor validador assine o HashAtual de um bloco aprovado.
func AssinarHashBloco(hashAtual string, chavePrivadaEmpresaHex string) (string, error) {
	privBytes, err := hex.DecodeString(chavePrivadaEmpresaHex)
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		return "", fmt.Errorf("chave privada da empresa inválida")
	}

	assinatura := ed25519.Sign(ed25519.PrivateKey(privBytes), []byte(hashAtual))
	return hex.EncodeToString(assinatura), nil
}

// VerificarAssinaturaBloco confere se uma empresa realmente aprovou o HashAtual daquele bloco.
func VerificarAssinaturaBloco(hashAtual string, chavePublicaEmpresaHex string, assinaturaHex string) bool {
	pubBytes, err := hex.DecodeString(chavePublicaEmpresaHex)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return false
	}

	sigBytes, err := hex.DecodeString(assinaturaHex)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return false
	}

	return ed25519.Verify(ed25519.PublicKey(pubBytes), []byte(hashAtual), sigBytes)
}
