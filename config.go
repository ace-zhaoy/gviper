package gviper

import (
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ace-zhaoy/errors"
	"github.com/ace-zhaoy/go-utils/uslice"
	"github.com/mitchellh/mapstructure"
	"github.com/spf13/viper"
)

func Default(configPath string) *Config {
	return NewConfigWithOptions(
		WithConfigPath(configPath),
		WithDecoderConfigOptions(func(dc *mapstructure.DecoderConfig) {
			dc.DecodeHook = mapstructure.ComposeDecodeHookFunc(
				dc.DecodeHook,
				mapstructure.StringToTimeHookFunc(time.RFC3339),
			)
		}),
	)
}

// Listener receives the Viper instance for this load, not a live view of future loads.
type Listener func(viper *viper.Viper) error

type configParam struct {
	loadMu     sync.Mutex
	configName string
	configType string
	configFile string
	binding    *binding
	onChange   Listener
	watch      *fileWatch
}

type Config struct {
	mu                   sync.RWMutex
	viper                *viper.Viper
	configPath           string
	defaultConfigType    string
	configs              []*configParam
	notifications        []Notification
	decoderConfigOptions []viper.DecoderConfigOption
}

func NewConfig(configPath string, names ...string) *Config {
	c := &Config{
		viper:             viper.New(),
		configPath:        configPath,
		defaultConfigType: "yaml",
	}
	c.Register(names...)
	return c
}

func NewConfigWithOptions(options ...Option) *Config {
	c := &Config{
		viper:             viper.New(),
		configPath:        ".",
		defaultConfigType: "yaml",
	}
	for _, option := range options {
		option(c)
	}
	return c
}

func (c *Config) AutomaticEnv() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.viper.AutomaticEnv()
}

func (c *Config) AllowEmptyEnv(allowEmptyEnv bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.viper.AllowEmptyEnv(allowEmptyEnv)
}

func (c *Config) parseName(name string) (configName string, configType string, configFile string) {
	fileName := filepath.Base(name)
	fileExt := filepath.Ext(fileName)
	if fileExt == "" {
		return name, c.defaultConfigType, filepath.Join(c.configPath, name+"."+c.defaultConfigType)
	}
	return fileName[:len(fileName)-len(fileExt)], fileExt[1:], filepath.Join(c.configPath, name)
}

func (c *Config) find(configName string) *configParam {
	for _, v := range c.configs {
		if v.configName == configName {
			return v
		}
	}
	return nil
}

func (c *Config) add(configName string, configType string, configFile string) *configParam {
	if cp := c.find(configName); cp != nil {
		return cp
	}
	cp := &configParam{
		configName: configName,
		configType: configType,
		configFile: configFile,
	}

	c.configs = append(c.configs, cp)

	return cp
}

func (c *Config) resolveConfigParam(name string) *configParam {
	configName, fileType, filePath := c.parseName(name)
	return c.add(configName, fileType, filePath)
}

func (c *Config) Register(names ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	uslice.ForEach(names, func(name string) { c.resolveConfigParam(name) })
}

func (c *Config) OnChange(name string, listener Listener) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := c.resolveConfigParam(name)
	cp.onChange = listener
}

// Bind decodes plain configuration data into the supplied pointer using json
// tags. Missing fields keep their defaults from the first decode attempt. Do
// not read the destination concurrently with a load; use the getters or
// publish a copy from a listener.
func (c *Config) Bind(name string, data any) {
	c.BindWithTag(name, data, "json")
}

func (c *Config) BindWithTag(name string, data any, tagName string, decoderConfigOptions ...viper.DecoderConfigOption) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.resolveConfigParam(name).binding = newBinding(data, tagName, decoderConfigOptions)
}

func (c *Config) BindAndListen(name string, data any, listener Listener) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := c.resolveConfigParam(name)
	cp.binding = newBinding(data, "json", nil)
	cp.onChange = listener
}

func (c *Config) RegisterNotification(notifications ...Notification) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.notifications = append(c.notifications, notifications...)
}

func (c *Config) notify(configName string, err error) {
	c.mu.RLock()
	notifications := append([]Notification(nil), c.notifications...)
	c.mu.RUnlock()
	if len(notifications) == 0 {
		log.Printf("gviper: %v", err)
	}
	for _, n := range notifications {
		n.Notify(configName, err)
	}
}

func (c *Config) registered() []*configParam {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]*configParam(nil), c.configs...)
}

func (c *Config) load(cp *configParam, filename string) (err error) {
	cp.loadMu.Lock()
	defer cp.loadMu.Unlock()
	defer errors.Recover(func(e error) { err = e })

	v := viper.New()
	v.SetConfigType(cp.configType)
	v.SetConfigFile(filename)
	if err := v.ReadInConfig(); err != nil {
		return errors.Wrap(err, "read config [%s] error", cp.configName)
	}
	c.mu.RLock()
	b, listener := cp.binding, cp.onChange
	opts := append([]viper.DecoderConfigOption(nil), c.decoderConfigOptions...)
	c.mu.RUnlock()
	if b != nil {
		if err := b.decode(v, opts); err != nil {
			return errors.Wrap(err, "unmarshal config [%s] failed", cp.configName)
		}
	}
	c.publish(cp.configName, v.AllSettings())
	if listener != nil {
		return errors.Wrap(listener(v), "onchange config [%s] failed", cp.configName)
	}
	return nil
}

func (c *Config) publish(name string, settings map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Viper.Set writes dotted keys into the existing parent map. Detach it
	// first so readers holding an earlier Get or Sub keep a stable view.
	if root, _, nested := strings.Cut(name, "."); nested {
		if parent, ok := c.viper.Get(root).(map[string]any); ok {
			c.viper.Set(root, parent)
		}
	}
	c.viper.Set(name, settings)
}

// Load publishes files in registration order and stops at the first error.
// Read and decode errors leave that file unchanged. Listeners run synchronously
// after publication and must not call Load on the same Config.
func (c *Config) Load() error {
	for _, cp := range c.registered() {
		if err := c.load(cp, cp.configFile); err != nil {
			c.notify(cp.configName, err)
			return err
		}
	}
	return nil
}

func read[T any](c *Config, key string, get func(string) T) T {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return get(key)
}

func readDefault[T any](c *Config, key string, fallback T, get func(string) T) T {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.viper.IsSet(key) {
		return fallback
	}
	return get(key)
}

func (c *Config) Has(key string) bool {
	return c.IsSet(key)
}

func (c *Config) Get(key string) any {
	return read(c, key, c.viper.Get)
}

func (c *Config) IsSet(key string) bool {
	return read(c, key, c.viper.IsSet)
}

func (c *Config) GetString(key string) string {
	return read(c, key, c.viper.GetString)
}

func (c *Config) GetBool(key string) bool {
	return read(c, key, c.viper.GetBool)
}

func (c *Config) GetInt(key string) int {
	return read(c, key, c.viper.GetInt)
}

func (c *Config) GetInt32(key string) int32 {
	return read(c, key, c.viper.GetInt32)
}

func (c *Config) GetInt64(key string) int64 {
	return read(c, key, c.viper.GetInt64)
}

func (c *Config) GetUint(key string) uint {
	return read(c, key, c.viper.GetUint)
}

func (c *Config) GetUint32(key string) uint32 {
	return read(c, key, c.viper.GetUint32)
}

func (c *Config) GetUint64(key string) uint64 {
	return read(c, key, c.viper.GetUint64)
}

func (c *Config) GetFloat64(key string) float64 {
	return read(c, key, c.viper.GetFloat64)
}

func (c *Config) GetTime(key string) time.Time {
	return read(c, key, c.viper.GetTime)
}

func (c *Config) GetDuration(key string) time.Duration {
	return read(c, key, c.viper.GetDuration)
}

func (c *Config) GetIntSlice(key string) []int {
	return read(c, key, c.viper.GetIntSlice)
}

func (c *Config) GetStringSlice(key string) []string {
	return read(c, key, c.viper.GetStringSlice)
}

func (c *Config) GetStringMap(key string) map[string]any {
	return read(c, key, c.viper.GetStringMap)
}

func (c *Config) GetStringMapString(key string) map[string]string {
	return read(c, key, c.viper.GetStringMapString)
}

func (c *Config) GetStringMapStringSlice(key string) map[string][]string {
	return read(c, key, c.viper.GetStringMapStringSlice)
}

func (c *Config) GetSizeInBytes(key string) uint {
	return read(c, key, c.viper.GetSizeInBytes)
}

func (c *Config) Sub(key string) *viper.Viper {
	return read(c, key, c.viper.Sub)
}

func (c *Config) AllSettings() map[string]any {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.viper.AllSettings()
}

func (c *Config) Default(key string, defaultValue any) any {
	return readDefault(c, key, defaultValue, c.viper.Get)
}

func (c *Config) DefaultString(key string, defaultValue string) string {
	return readDefault(c, key, defaultValue, c.viper.GetString)
}

func (c *Config) DefaultBool(key string, defaultValue bool) bool {
	return readDefault(c, key, defaultValue, c.viper.GetBool)
}

func (c *Config) DefaultInt(key string, defaultValue int) int {
	return readDefault(c, key, defaultValue, c.viper.GetInt)
}

func (c *Config) DefaultInt32(key string, defaultValue int32) int32 {
	return readDefault(c, key, defaultValue, c.viper.GetInt32)
}

func (c *Config) DefaultInt64(key string, defaultValue int64) int64 {
	return readDefault(c, key, defaultValue, c.viper.GetInt64)
}

func (c *Config) DefaultUint(key string, defaultValue uint) uint {
	return readDefault(c, key, defaultValue, c.viper.GetUint)
}

func (c *Config) DefaultUint32(key string, defaultValue uint32) uint32 {
	return readDefault(c, key, defaultValue, c.viper.GetUint32)
}

func (c *Config) DefaultUint64(key string, defaultValue uint64) uint64 {
	return readDefault(c, key, defaultValue, c.viper.GetUint64)
}

func (c *Config) DefaultFloat64(key string, defaultValue float64) float64 {
	return readDefault(c, key, defaultValue, c.viper.GetFloat64)
}

func (c *Config) DefaultTime(key string, defaultValue time.Time) time.Time {
	return readDefault(c, key, defaultValue, c.viper.GetTime)
}

func (c *Config) DefaultDuration(key string, defaultValue time.Duration) time.Duration {
	return readDefault(c, key, defaultValue, c.viper.GetDuration)
}

func (c *Config) DefaultIntSlice(key string, defaultValue []int) []int {
	return readDefault(c, key, defaultValue, c.viper.GetIntSlice)
}

func (c *Config) DefaultStringSlice(key string, defaultValue []string) []string {
	return readDefault(c, key, defaultValue, c.viper.GetStringSlice)
}

func (c *Config) DefaultStringMap(key string, defaultValue map[string]any) map[string]any {
	return readDefault(c, key, defaultValue, c.viper.GetStringMap)
}

func (c *Config) DefaultStringMapString(key string, defaultValue map[string]string) map[string]string {
	return readDefault(c, key, defaultValue, c.viper.GetStringMapString)
}

func (c *Config) DefaultStringMapStringSlice(key string, defaultValue map[string][]string) map[string][]string {
	return readDefault(c, key, defaultValue, c.viper.GetStringMapStringSlice)
}

func (c *Config) DefaultSizeInBytes(key string, defaultValue uint) uint {
	return readDefault(c, key, defaultValue, c.viper.GetSizeInBytes)
}
