package splash

import (
	"fmt"
	"path/filepath"
	"strconv"

	"splashmanager/store"
)

// EngineLaunch is the resolved command for serving one model with one
// engine: the executable to run, its argv (the engine's own subcommand and
// serve flags first) and any extra env entries the engine needs (the native
// mlx-serve binary loads its dylibs from <dir>/lib).
type EngineLaunch struct {
	Kind EngineKind
	Bin  string
	Args []string
	Env  []string
}

// launchEngine resolves the command that serves one model with one engine.
// EngineSplash keeps the historical path (the runtime launcher prepares the
// model and spawns the native engine, which speaks the SPLH pipe); EngineMLXServe
// runs the native mlx-serve binary directly, which serves the HTTP surface
// itself. persistentTakesValue asks the launcher whether --persistent-cache
// takes a spelled value (older engines) or is a bare flag.
func launchEngine(kind EngineKind, binPath, modelID, modelPath string, overrideFlags map[string]any, launchOpts map[string]string, port int, persistentTakesValue bool) (EngineLaunch, error) {
	switch kind {
	case EngineMLXServe:
		if binPath == "" {
			return EngineLaunch{}, fmt.Errorf("mlx-serve not installed — install it in Settings → Engine")
		}
		return launchMLXServe(binPath, modelPath, overrideFlags, launchOpts, port), nil
	default:
		bin, launchArgs, err := launchCmd(binPath)
		if err != nil {
			return EngineLaunch{}, err
		}
		args := buildServeArgs(modelID, modelPath, overrideFlags, launchOpts, port, persistentCacheTakesValue(bin, launchArgs))
		args = append(launchArgs, args...)
		return EngineLaunch{Kind: kind, Bin: bin, Args: args}, nil
	}
}

// launchMLXServe builds the mlx-serve serve argv for a model directory. The
// native binary takes the subcommand `serve`, discovers the model dir and
// binds its own HTTP server on the port; its dylibs live in <dir>/lib.
func launchMLXServe(binPath, modelPath string, overrideFlags map[string]any, launchOpts map[string]string, port int) EngineLaunch {
	env := []string{}
	if binPath != "" {
		env = append(env, "DYLD_LIBRARY_PATH="+filepath.Join(filepath.Dir(binPath), "lib"))
	}
	args := []string{"serve", "--model-dir", modelPath, "--port", strconv.Itoa(port)}
	// mlx-serve flags the app maps today (docs/mlx-serve.md): the generation
	// ceiling and the context ceiling; unknown keys are not passed.
	if v := stringDefault(overrideFlags["max_tokens"], launchOpts["max_tokens"]); v != "" {
		args = append(args, "--max-tokens", v)
	}
	if v := stringDefault(overrideFlags["max_context"], launchOpts["max_context"]); v != "" && v != "auto" {
		args = append(args, "--ctx-size", v)
	}
	// the model's type tag steers how it is served: a pure-text LLM runs
	// without the vision encoder (docs/mlx-serve.md --no-vision), a VLM keeps
	// vision enabled (the default), embeddings need no extra flag.
	switch stringDefault(overrideFlags[store.OverrideModelType], launchOpts[store.OverrideModelType]) {
	case store.ModelTypeLLM:
		args = append(args, "--no-vision")
	}
	return EngineLaunch{Kind: EngineMLXServe, Bin: binPath, Args: args, Env: env}
}
