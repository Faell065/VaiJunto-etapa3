package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"projeto_redes/blockchain"
)

type parChaves struct{ publica, privada string }

func main() {
	configDir := flag.String("config-dir", "config", "diretório com os JSONs das empresas")
	envFile := flag.String("env", ".env.local", "arquivo local ignorado pelo Git para guardar chaves privadas")
	flag.Parse()

	chaves := make(map[string]parChaves)
	for _, id := range []string{"empresa_a", "empresa_b", "empresa_c"} {
		pub, priv, err := blockchain.GerarParDeChaves()
		if err != nil {
			fatal(err)
		}
		chaves[id] = parChaves{publica: pub, privada: priv}
	}

	for _, id := range []string{"empresa_a", "empresa_b", "empresa_c"} {
		for _, rel := range []string{id + ".json", filepath.Join("docker", id+".json")} {
			path := filepath.Join(*configDir, rel)
			if err := atualizarConfiguracao(path, id, chaves); err != nil {
				fatal(err)
			}
		}
	}

	conteudo := "# NÃO versionar este arquivo. Contém chaves privadas Ed25519.\n"
	for _, id := range []string{"empresa_a", "empresa_b", "empresa_c"} {
		nome := "VAIJUNTO_CHAVE_PRIVADA_" + id[len("empresa_"):]
		conteudo += fmt.Sprintf("%s=%s\n", nome, chaves[id].privada)
	}
	if err := os.WriteFile(*envFile, []byte(conteudo), 0600); err != nil {
		fatal(err)
	}
	fmt.Printf("Identidades novas criadas. Configurações públicas atualizadas; segredos gravados em %s.\n", *envFile)
}

func atualizarConfiguracao(path, empresaID string, chaves map[string]parChaves) error {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var cfg map[string]any
	if err := json.Unmarshal(bytes, &cfg); err != nil {
		return err
	}
	empresa, ok := cfg["empresa"].(map[string]any)
	if !ok {
		return fmt.Errorf("configuração sem empresa: %s", path)
	}
	empresa["chave_publica"] = chaves[empresaID].publica
	cfg["chave_privada_env"] = "VAIJUNTO_CHAVE_PRIVADA_" + empresaID[len("empresa_"):]
	delete(cfg, "chave_privada")
	pares, _ := cfg["pares"].([]any)
	for _, item := range pares {
		par, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id, _ := par["id"].(string)
		if chave, existe := chaves[id]; existe {
			par["chave_publica"] = chave.publica
		}
	}
	resultado, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(resultado, '\n'), 0600)
}

func fatal(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
