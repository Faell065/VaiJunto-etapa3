// Package configuracao define a identidade e os endereços da instância.
package configuracao

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"projeto_redes/blockchain"
	"strings"
)

type Empresa struct {
	ID           string `json:"id"`
	Nome         string `json:"nome"`
	URL          string `json:"url"`
	ChavePublica string `json:"chave_publica,omitempty"` // Chave pública Ed25519 do nó
}

type Configuracao struct {
	Empresa         Empresa   `json:"empresa"`
	ChavePrivada    string    `json:"chave_privada,omitempty"` // Chave privada Ed25519 desta instância
	ChavePrivadaEnv string    `json:"chave_privada_env,omitempty"`
	EnderecoTCP     string    `json:"endereco_tcp"`
	EnderecoHTTP    string    `json:"endereco_http"`
	DiretorioDados  string    `json:"diretorio_dados"`
	Pares           []Empresa `json:"pares"`
	ChaveHMAC       string    `json:"chave_hmac,omitempty"`
}

func Carregar(caminho string) (Configuracao, error) {
	var c Configuracao
	carregarArquivoEnvLocal(caminho)
	f, err := os.Open(caminho)
	if err != nil {
		return c, err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, fmt.Errorf("configuração inválida: %w", err)
	}
	var extra interface{}
	if err := d.Decode(&extra); err != io.EOF {
		return c, fmt.Errorf("o arquivo deve conter somente um objeto JSON")
	}
	if c.ChavePrivadaEnv != "" {
		c.ChavePrivada = os.Getenv(c.ChavePrivadaEnv)
		if c.ChavePrivada == "" {
			return c, fmt.Errorf("variável de ambiente %s ausente; gere e configure uma chave privada Ed25519", c.ChavePrivadaEnv)
		}
	}
	if err := c.Validar(); err != nil {
		return c, err
	}
	if !filepath.IsAbs(c.DiretorioDados) {
		c.DiretorioDados = filepath.Join(filepath.Dir(caminho), c.DiretorioDados)
	}
	c.DiretorioDados, err = filepath.Abs(c.DiretorioDados)
	return c, err
}

// carregarArquivoEnvLocal permite iniciar instâncias locais sem exportar manualmente os segredos.
// Em containers, as variáveis são injetadas pelo Compose e nenhum arquivo secreto é copiado à imagem.
func carregarArquivoEnvLocal(caminhoConfig string) {
	dir, err := filepath.Abs(filepath.Dir(caminhoConfig))
	if err != nil {
		return
	}
	for {
		arquivo := filepath.Join(dir, ".env.local")
		f, err := os.Open(arquivo)
		if err == nil {
			scanner := bufio.NewScanner(f)
			for scanner.Scan() {
				linha := strings.TrimSpace(scanner.Text())
				if linha == "" || strings.HasPrefix(linha, "#") {
					continue
				}
				chave, valor, ok := strings.Cut(linha, "=")
				if !ok || strings.TrimSpace(chave) == "" {
					continue
				}
				chave, valor = strings.TrimSpace(chave), strings.TrimSpace(valor)
				if _, definida := os.LookupEnv(chave); !definida {
					_ = os.Setenv(chave, valor)
				}
			}
			_ = f.Close()
			return
		}
		pai := filepath.Dir(dir)
		if pai == dir {
			return
		}
		dir = pai
	}
}

func (c Configuracao) Validar() error {
	for _, endereco := range []string{c.EnderecoTCP, c.EnderecoHTTP} {
		_, porta, err := net.SplitHostPort(endereco)
		if err != nil {
			return fmt.Errorf("endereço inválido %q: use host:porta", endereco)
		}
		n, err := net.LookupPort("tcp", porta)
		if err != nil || n <= 0 {
			return fmt.Errorf("porta inválida em %q", endereco)
		}
	}
	if c.EnderecoTCP == c.EnderecoHTTP {
		return fmt.Errorf("TCP e HTTP devem usar endereços distintos")
	}
	if c.ChavePrivada != "" {
		pub, err := blockchain.ChavePublicaDaPrivada(c.ChavePrivada)
		if err != nil || c.Empresa.ChavePublica == "" || pub != c.Empresa.ChavePublica {
			return fmt.Errorf("chave privada da instância não corresponde à chave pública configurada")
		}
	}
	if strings.TrimSpace(c.DiretorioDados) == "" {
		return fmt.Errorf("diretorio_dados é obrigatório")
	}
	ids := make(map[string]bool)
	urls := make(map[string]bool)
	for _, e := range append([]Empresa{c.Empresa}, c.Pares...) {
		if strings.TrimSpace(e.ID) == "" || strings.TrimSpace(e.Nome) == "" {
			return fmt.Errorf("toda empresa precisa de id e nome")
		}
		if ids[e.ID] {
			return fmt.Errorf("id de empresa repetido: %s", e.ID)
		}
		ids[e.ID] = true
		u, err := url.Parse(e.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("URL base inválida para %s: %q", e.ID, e.URL)
		}
		chave := strings.TrimRight(strings.ToLower(e.URL), "/")
		if urls[chave] {
			return fmt.Errorf("URL repetida: %s", e.URL)
		}
		urls[chave] = true
	}
	return nil
}
