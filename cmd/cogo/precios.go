package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/diegoparras/cogo/internal/gateway"
)

// cmdPrecios: `cogo precios tokedex` trae los precios del catálogo de Tokedex
// (Artificial Analysis) a .cogo/precios.json, con su fuente y fecha, sin pisar
// los que cargaste a mano. Con -archivo usa un catalog.json bajado aparte (para
// un servidor sin salida a internet).
func cmdPrecios(args []string) error {
	if len(args) == 0 || args[0] != "tokedex" {
		return fmt.Errorf("uso: cogo precios tokedex [-vault dir] [-archivo catalog.json]")
	}
	fs := flag.NewFlagSet("precios tokedex", flag.ExitOnError)
	dir := fs.String("vault", "vault", "vault directory")
	archivo := fs.String("archivo", "", "a catalog.json downloaded beforehand (default: download it)")
	_ = fs.Parse(args[1:])
	var b []byte
	var err error
	if *archivo != "" {
		b, err = os.ReadFile(*archivo)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		b, err = gateway.BajarCatalogoTokedex(ctx, os.Getenv("COGO_TOKEDEX_URL"))
	}
	if err != nil {
		return err
	}
	imp, err := gateway.ImportarPrecios(*dir, b)
	if err != nil {
		return err
	}
	fmt.Printf("precios de Tokedex (Artificial Analysis): %d nuevos, %d actualizados, %d iguales; revisión más reciente %s\n",
		imp.Agregados, imp.Actualizados, imp.Iguales, imp.Revisado)
	if len(imp.Respetados) > 0 {
		fmt.Printf("respetados (los cargaste a mano): %s\n", strings.Join(imp.Respetados, ", "))
	}
	return nil
}
