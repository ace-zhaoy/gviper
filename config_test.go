package gviper

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ace-zhaoy/errors"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefault(t *testing.T) {
	d := t.TempDir()
	t.Logf("tmpdir: %s", d)
	serverConfigFile := filepath.Join(d, "server.yaml")
	err := os.WriteFile(serverConfigFile, []byte("name: gviper\ndate: 2021-11-17T16:25:15+08:00"), 0644)
	if err != nil {
		t.Fatalf("Failed to create server.yaml: %v", err)
	}

	type MyServer struct {
		Name string    `json:"name"`
		Date time.Time `json:"date"`
	}
	var myServer MyServer

	config := Default(d)
	config.Bind("server", &myServer)
	err = config.Load()
	if err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}

	td, _ := time.Parse(time.RFC3339, "2021-11-17T16:25:15+08:00")
	assert.Equal(t, MyServer{
		Name: "gviper",
		Date: td,
	}, myServer)
}

func TestNewConfig(t *testing.T) {
	config := NewConfig("/test/path")

	if config.configPath != "/test/path" {
		t.Errorf("Expected config path to be /test/path, got %s", config.configPath)
	}
}

func TestConfig_AutomaticEnv(t *testing.T) {
	config := NewConfig(".")
	config.AutomaticEnv()
	t.Setenv("TEST_ENV", "test")
	t.Setenv("TEST_ENV_2", "")

	if config.viper.Get("test_env") != "test" {
		t.Errorf("Expected test_env to be test, got %s", config.viper.Get("test_env"))
	}
	if config.viper.Get("test_env_2") != nil {
		t.Errorf("Expected test_env_2 to be nil, got %s", config.viper.Get("test_env_2"))
	}

	if config.viper.Get("test_env_3") != nil {
		t.Errorf("Expected test_env_3 to be nil, got %s", config.viper.Get("test_env_3"))
	}
}

func TestConfig_AllowEmptyEnv(t *testing.T) {
	config := NewConfig(".")
	config.AutomaticEnv()
	config.AllowEmptyEnv(true)
	t.Setenv("TEST_ENV", "test")
	t.Setenv("TEST_ENV_2", "")

	if config.viper.Get("test_env") != "test" {
		t.Errorf("Expected test_env to be test, got %s", config.viper.Get("test_env"))
	}
	if config.viper.Get("test_env_2") != "" {
		t.Errorf("Expected test_env_2 to be '', got %s", config.viper.Get("test_env_2"))
	}

	if config.viper.Get("test_env_3") != nil {
		t.Errorf("Expected test_env_3 to be nil, got %s", config.viper.Get("test_env_3"))
	}
}

func TestConfig_Register(t *testing.T) {
	dir := t.TempDir()
	config := NewConfig(dir, "config1")
	config.Register("config2")
	config.Register("config3.json")
	wants := []struct{ configName, configType, configFile string }{
		{
			configName: "config1",
			configType: "yaml",
			configFile: filepath.Join(dir, "config1.yaml"),
		},
		{
			configName: "config2",
			configType: "yaml",
			configFile: filepath.Join(dir, "config2.yaml"),
		},
		{
			configName: "config3",
			configType: "json",
			configFile: filepath.Join(dir, "config3.json"),
		},
	}

	if len(config.configs) != len(wants) {
		t.Fatalf("Expected %d configs, got %d", len(wants), len(config.configs))
	}

	for i, want := range wants {
		if config.configs[i].configName != want.configName {
			t.Errorf("Expected config name to be %s, got %s", want.configName, config.configs[i].configName)
		}
		if config.configs[i].configType != want.configType {
			t.Errorf("Expected config type to be %s, got %s", want.configType, config.configs[i].configType)
		}
		if config.configs[i].configFile != want.configFile {
			t.Errorf("Expected config file to be %s, got %s", want.configFile, config.configs[i].configFile)
		}
	}
}

func TestDefaultConfigType(t *testing.T) {
	type args struct {
		defaultConfigType string
	}
	tests := []struct {
		name string
		args args
		want string
	}{
		{
			name: "test json",
			args: args{defaultConfigType: "json"},
			want: "json",
		},
		{
			name: "test ini",
			args: args{defaultConfigType: "ini"},
			want: "ini",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NewConfig(".")
			got.defaultConfigType = tt.args.defaultConfigType
			got.Register("config1")
			if got.configs[0].configType != tt.want {
				t.Errorf("Expected config type to be %s, got %s", tt.want, got.configs[0].configType)
			}
		})
	}
}

func TestConfig_RegisterNotification(t *testing.T) {
	config := NewConfig("/test/path", "config.yaml")
	notification1 := &MockNotification{}
	notification2 := &MockNotification{}

	config.RegisterNotification(notification1, notification2)

	if len(config.notifications) != 2 {
		t.Errorf("Expected 2 notifications, got %d", len(config.notifications))
	}

	if config.notifications[0] != notification1 {
		t.Error("Expected first notification to be notification1")
	}

	if config.notifications[1] != notification2 {
		t.Error("Expected second notification to be notification2")
	}
}

func TestConfig_Load(t *testing.T) {
	d := t.TempDir()
	t.Logf("tmpdir: %s", d)
	err := os.WriteFile(filepath.Join(d, "server.yaml"), []byte("name: gviper\nenv: test\nhttp:\n  port: 8080"), 0644)
	if err != nil {
		t.Fatalf("Failed to create server.yaml: %v", err)
	}

	err = os.WriteFile(filepath.Join(d, "log.toml"), []byte("type = \"console\"\nlevel = \"ACCESS\""), 0644)
	if err != nil {
		t.Fatalf("Failed to create log.toml: %v", err)
	}

	config := NewConfig(d, "server", "log.toml")
	err = config.Load()
	if err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}
	type args struct {
		key string
	}
	tests := []struct {
		name string
		args args
		want any
	}{
		{
			name: "test1",
			args: args{"server.name"},
			want: "gviper",
		},
		{
			name: "test2",
			args: args{"server.env"},
			want: "test",
		},
		{
			name: "test3",
			args: args{"server.http.port"},
			want: 8080,
		},
		{
			name: "test4",
			args: args{"log.type"},
			want: "console",
		},
		{
			name: "test5",
			args: args{"log.level"},
			want: "ACCESS",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if config.Get(tt.args.key) != tt.want {
				t.Errorf("Expected config value to be %v, got %v", tt.want, config.Get(tt.args.key))
			}
		})
	}
}

func TestConfig_Load_error(t *testing.T) {
	config := NewConfig(t.TempDir(), "server", "log.toml")
	var notified error
	config.RegisterNotification(notificationFunc(func(name string, err error) {
		assert.Equal(t, "server", name)
		notified = err
	}))
	err := config.Load()
	require.Error(t, err)
	assert.Equal(t, err, notified)
	assert.True(t, errors.Is(err, errors.NewWithMessage("read config [server] error")))
}

func writeConfig(t *testing.T, filename, contents string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filename, []byte(contents), 0644))
}

func replaceConfig(t *testing.T, filename, contents string) {
	t.Helper()
	tmp := filename + ".tmp"
	writeConfig(t, tmp, contents)
	deadline := time.Now().Add(time.Second)
	for {
		err := os.Rename(tmp, filename)
		if runtime.GOOS != "windows" || !os.IsPermission(err) || time.Now().After(deadline) {
			require.NoError(t, err)
			return
		}
		// Windows can deny replacement while the watcher is reading the old file.
		time.Sleep(5 * time.Millisecond)
	}
}

func eventually(t *testing.T, condition func() bool) {
	t.Helper()
	require.Eventually(t, condition, 5*time.Second, 5*time.Millisecond)
}

func TestConfig_Watch(t *testing.T) {
	d := t.TempDir()
	serverFile := filepath.Join(d, "server.yaml")
	logFile := filepath.Join(d, "log.toml")
	writeConfig(t, serverFile, "name: gviper")
	writeConfig(t, logFile, `level = "ACCESS"`)

	config := NewConfig(d, "server", "log.toml")
	require.NoError(t, config.Load())
	config.Watch()
	t.Cleanup(config.StopWatching)
	first := config.find("server").watch
	config.Watch()
	require.NotNil(t, first)
	assert.Same(t, first, config.find("server").watch)

	replaceConfig(t, serverFile, "name: gviper\nenv: test")
	replaceConfig(t, logFile, "level = \"ACCESS\"\nrotate = 1")
	eventually(t, func() bool {
		return config.GetString("server.env") == "test" && config.DefaultInt("log.rotate", -1) == 1
	})
	assert.Equal(t, "gviper", config.GetString("server.name"))
	assert.Equal(t, "ACCESS", config.GetString("log.level"))
}

func TestConfig_OnChange(t *testing.T) {
	d := t.TempDir()
	filename := filepath.Join(d, "server.yaml")
	writeConfig(t, filename, "env: first")
	var latest atomic.Value
	config := NewConfig(d)
	config.OnChange("server", func(v *viper.Viper) error {
		latest.Store([2]string{v.GetString("env"), config.GetString("server.env")})
		return nil
	})
	require.NoError(t, config.Load())
	assert.Equal(t, [2]string{"first", "first"}, latest.Load())
	config.Watch()
	t.Cleanup(config.StopWatching)

	replaceConfig(t, filename, "env: second")
	eventually(t, func() bool { return latest.Load() == [2]string{"second", "second"} })
}

func TestConfig_Bind(t *testing.T) {
	type server struct {
		Name string `json:"app_name" yaml:"service"`
	}
	for _, key := range []string{"app_name", "service"} {
		t.Run(key, func(t *testing.T) {
			d := t.TempDir()
			filename := filepath.Join(d, "server.yaml")
			writeConfig(t, filename, key+": first")
			config := NewConfig(d)
			var bound server
			if key == "app_name" {
				config.Bind("server", &bound)
			} else {
				config.BindWithTag("server", &bound, "yaml")
			}
			var latest atomic.Value
			config.OnChange("server", func(*viper.Viper) error {
				latest.Store(bound)
				return nil
			})
			require.NoError(t, config.Load())
			assert.Equal(t, server{"first"}, bound)
			config.Watch()
			t.Cleanup(config.StopWatching)
			replaceConfig(t, filename, key+": second")
			eventually(t, func() bool { return latest.Load() == (server{"second"}) })
		})
	}
}

type notificationFunc func(string, error)

func (f notificationFunc) Notify(name string, err error) { f(name, err) }

func TestConfig_ReloadBinding(t *testing.T) {
	type endpoint struct{ Host string }
	type settings struct {
		Endpoint *endpoint
		Labels   map[string]string
		Ports    []int
		Limit    int
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "app.json")
	bound := settings{&endpoint{"default"}, map[string]string{"base": "on"}, []int{80}, 1}
	cfg := NewConfig(dir)
	calls := 0
	cfg.BindAndListen("app.json", &bound, func(*viper.Viper) error {
		calls++
		return nil
	})

	writeConfig(t, file, `{"endpoint":{"host":"live"},"labels":{"live":"yes"},"ports":[443],"limit":2}`)
	require.NoError(t, cfg.Load())
	want := settings{&endpoint{"live"}, map[string]string{"base": "on", "live": "yes"}, []int{443}, 2}
	require.Equal(t, want, bound)
	previous := bound

	for _, invalid := range []string{
		`{"limit":`,
		`{"endpoint":{"host":"bad"},"labels":{"bad":"yes"},"ports":[22],"limit":"oops"}`,
	} {
		writeConfig(t, file, invalid)
		require.Error(t, cfg.Load())
		assert.Equal(t, want, bound)
		assert.Equal(t, "live", cfg.GetString("app.endpoint.host"))
		assert.False(t, cfg.Has("app.labels.bad"))
		assert.Equal(t, 1, calls)
	}

	writeConfig(t, file, `{}`)
	require.NoError(t, cfg.Load())
	assert.Equal(t, settings{&endpoint{"default"}, map[string]string{"base": "on"}, []int{80}, 1}, bound)
	assert.False(t, cfg.Has("app.limit"))
	assert.Equal(t, want, previous)
	assert.Equal(t, 2, calls)
}

func TestConfig_LoadListenerError(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, filepath.Join(dir, "server.yaml"), "port: 443")
	cfg := NewConfig(dir)
	var bound struct{ Port int }
	cause := errors.NewWithMessage("listener failed")
	cfg.BindAndListen("server", &bound, func(*viper.Viper) error { return cause })
	var notified error
	cfg.RegisterNotification(notificationFunc(func(name string, err error) {
		assert.Equal(t, "server", name)
		notified = err
	}))
	err := cfg.Load()
	require.ErrorIs(t, err, cause)
	assert.Equal(t, err, notified)
	assert.Equal(t, 443, bound.Port)
	assert.Equal(t, 443, cfg.GetInt("server.port"))
}

func TestConfig_ReloadWithReaders(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "app.primary.yaml")
	writeConfig(t, file, "name: before")
	writeConfig(t, filepath.Join(dir, "app.replica.yaml"), "name: replica")
	cfg := NewConfig(dir, "app.primary.yaml", "app.replica.yaml")
	require.NoError(t, cfg.Load())
	before := cfg.Sub("app")
	require.NotNil(t, before)

	var readers sync.WaitGroup
	stop := make(chan struct{})
	defer func() { close(stop); readers.Wait() }()
	for i := 0; i < 4; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
					cfg.AllSettings()
					cfg.DefaultString("app.primary.name", "")
					before.GetString("primary.name")
				}
			}
		}()
	}
	writeConfig(t, file, "name: after")
	for i := 0; i < 5; i++ {
		require.NoError(t, cfg.Load())
	}
	assert.Equal(t, "after", cfg.GetString("app.primary.name"))
	assert.Equal(t, "before", before.GetString("primary.name"))
}

func TestConfig_WatchLifecycle(t *testing.T) {
	dir := t.TempDir()
	cwd, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(dir))
	t.Cleanup(func() { require.NoError(t, os.Chdir(cwd)) })

	cfg := NewConfig(".", filepath.Join("nested", "server.yaml"))
	notices := make(chan error, 1)
	cfg.RegisterNotification(notificationFunc(func(_ string, err error) {
		select {
		case notices <- err:
		default:
		}
	}))
	expectNotice := func(message string) {
		t.Helper()
		select {
		case err := <-notices:
			require.True(t, errors.Is(err, errors.NewWithMessage(message)), "got: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatalf("no notification for %s", message)
		}
	}
	cfg.Watch()
	t.Cleanup(cfg.StopWatching)
	expectNotice("watch config [server] failed")

	require.NoError(t, os.Mkdir("nested", 0755))
	file := filepath.Join("nested", "server.yaml")
	writeConfig(t, file, "port: 80")
	require.NoError(t, cfg.Load())
	cfg.Watch()
	require.NoError(t, os.Remove(file))
	expectNotice("read config [server] error")
	assert.Equal(t, 80, cfg.GetInt("server.port"))
	replaceConfig(t, file, "port: 443")
	eventually(t, func() bool { return cfg.GetInt("server.port") == 443 })

	cfg.StopWatching()
	replaceConfig(t, file, "port: 8080")
	assert.Equal(t, 443, cfg.GetInt("server.port"))
	cfg.Watch()
	replaceConfig(t, file, "port: 9000")
	eventually(t, func() bool { return cfg.GetInt("server.port") == 9000 })
}

func TestConfig_StopWatchingWaitsForListener(t *testing.T) {
	dir := t.TempDir()
	cfg := NewConfig(dir)
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	cfg.OnChange("server", func(*viper.Viper) error {
		once.Do(func() { close(entered) })
		<-release
		return nil
	})
	cfg.Watch()
	t.Cleanup(cfg.StopWatching)
	var unblock sync.Once
	resume := func() { unblock.Do(func() { close(release) }) }
	t.Cleanup(resume)
	replaceConfig(t, filepath.Join(dir, "server.yaml"), "port: 80")
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("listener did not start")
	}
	stopped := make(chan struct{})
	go func() {
		cfg.StopWatching()
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Fatal("StopWatching returned while the listener was blocked")
	case <-time.After(50 * time.Millisecond):
	}
	resume()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("StopWatching did not return after the listener completed")
	}
}

func TestConfig_Watch_RegisterNotification(t *testing.T) {
	d := t.TempDir()
	filename := filepath.Join(d, "server.yaml")
	writeConfig(t, filename, "port: 80")
	var bound struct{ Port int }
	type notice struct {
		name string
		err  error
	}
	var latest atomic.Value
	config := NewConfig(d)
	config.Bind("server", &bound)
	config.RegisterNotification(notificationFunc(func(name string, err error) {
		latest.Store(notice{name, err})
	}))
	require.NoError(t, config.Load())
	require.Nil(t, latest.Load())
	config.Watch()
	t.Cleanup(config.StopWatching)
	for _, tt := range []struct{ contents, message string }{
		{"port: noport", "unmarshal config [server] failed"},
		{"port: [", "read config [server] error"},
	} {
		replaceConfig(t, filename, tt.contents)
		eventually(t, func() bool {
			n, ok := latest.Load().(notice)
			return ok && n.name == "server" && errors.Is(n.err, errors.NewWithMessage(tt.message))
		})
		assert.Equal(t, 80, config.GetInt("server.port"))
	}
	replaceConfig(t, filename, "port: 443")
	eventually(t, func() bool { return config.GetInt("server.port") == 443 })
}

func TestConfig_find(t *testing.T) {
	config := &Config{
		configs: []*configParam{
			{configName: "config1"},
			{configName: "config2"},
		},
	}

	result := config.find("config1")
	assert.NotNil(t, result)
	assert.Equal(t, "config1", result.configName)

	result = config.find("config3")
	assert.Nil(t, result)
}

func TestConfig_add(t *testing.T) {
	config := &Config{
		configs: []*configParam{},
	}

	configName := "test"
	configType := "yaml"
	configFile := "test.yaml"
	cp := config.add(configName, configType, configFile)
	assert.Equal(t, configName, cp.configName)
	assert.Equal(t, configType, cp.configType)
	assert.Equal(t, configFile, cp.configFile)
	assert.Equal(t, 1, len(config.configs))

	cp2 := config.add(configName, configType, configFile)
	assert.Equal(t, cp, cp2)
	assert.Equal(t, 1, len(config.configs))
}

func TestConfig_viper_method(t *testing.T) {
	config := NewConfig(".")
	m := map[string]any{
		"string":               "hello",
		"bool":                 true,
		"int":                  1,
		"int32":                int32(1),
		"int64":                int64(1),
		"uint":                 uint(1),
		"uint32":               uint32(1),
		"uint64":               uint64(1),
		"float64":              float64(1.0),
		"time":                 time.Unix(1725271117, 0),
		"duration":             time.Second,
		"intSlice":             []int{1, 2, 3},
		"stringSlice":          []string{"a", "b", "c"},
		"stringMap":            map[string]any{"a": "b", "c": "d"},
		"stringMapString":      map[string]string{"a": "b", "c": "d"},
		"stringMapStringSlice": map[string][]string{"a": {"b", "c"}, "d": {"e", "f"}},
		"sizeInBytes":          "1kb",
	}
	config.viper.Set("test", m)

	assert.Equal(t, true, config.Has("test.string"))
	assert.Equal(t, false, config.IsSet("test.string11"))
	assert.Equal(t, m["string"], config.GetString("test.string"))
	assert.Equal(t, m["bool"], config.GetBool("test.bool"))
	assert.Equal(t, m["int"], config.GetInt("test.int"))
	assert.Equal(t, m["int32"], config.GetInt32("test.int32"))
	assert.Equal(t, m["int64"], config.GetInt64("test.int64"))
	assert.Equal(t, m["uint"], config.GetUint("test.uint"))
	assert.Equal(t, m["uint32"], config.GetUint32("test.uint32"))
	assert.Equal(t, m["uint64"], config.GetUint64("test.uint64"))
	assert.Equal(t, m["float64"], config.GetFloat64("test.float64"))
	assert.Equal(t, m["time"], config.GetTime("test.time"))
	assert.Equal(t, m["duration"], config.GetDuration("test.duration"))
	assert.Equal(t, m["intSlice"], config.GetIntSlice("test.intSlice"))
	assert.Equal(t, m["stringSlice"], config.GetStringSlice("test.stringSlice"))
	assert.Equal(t, m["stringMap"], config.GetStringMap("test.stringMap"))
	assert.Equal(t, m["stringMapString"], config.GetStringMapString("test.stringMapString"))
	assert.Equal(t, m["stringMapStringSlice"], config.GetStringMapStringSlice("test.stringMapStringSlice"))
	assert.Equal(t, uint(1024), config.GetSizeInBytes("test.sizeInBytes"))
}
