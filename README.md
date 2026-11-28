# gviper

`gviper` 是一个基于 [Viper](https://github.com/spf13/viper) 的 Golang 配置管理库，提供了更加便捷的多配置文件加载、环境变量绑定、配置动态更新等功能。`gviper` 支持 YAML、JSON、TOML 等多种配置文件格式，并允许用户通过监听器在配置变化时触发相应的处理逻辑。

## 功能特性

- **支持多个配置文件**：允许同时加载和监听多个配置文件
- **动态配置加载**：支持配置文件的动态加载与更新。
- **配置解析**:结构化绑定配置到Go结构体
- **配置变更监听**：支持在配置文件发生变化时触发自定义回调。
- **通知机制**：在配置加载或更新失败时，发送通知。
- **多种配置文件格式支持**：支持 YAML、JSON、TOML 等格式。
- **环境变量支持**：可开启环境变量查询，并选择是否接受空值。

## 安装

使用 `go get` 命令安装 `gviper`：

```sh
go get github.com/ace-zhaoy/gviper
```

## 使用示例
### 基本使用
```go
import (
    "fmt"
    "github.com/ace-zhaoy/gviper"
)

func main() {
    // 当前目录下的 app.yaml、database.json、log.toml 三个文件
    config := gviper.NewConfig(".", "app", "database.json", "log.toml")
    
    // 加载配置文件
    if err := config.Load(); err != nil {
        panic(err)
    }

    // 读取配置项
    fmt.Println("App Name:", config.GetString("app.name"))
    fmt.Println("Database Port:", config.GetInt("database.port"))
    fmt.Println("Log Level:", config.GetString("log.level"))
}
```

### 配置文件热加载
```go
// 首次 Load 成功后启动监听，在服务退出时释放资源
config.Watch()
defer config.StopWatching()
```

`Watch()` 返回时已完成监听器的安装尝试，不会执行首次加载。重复调用不会重复监听；被替换或重新创建的配置文件仍会被监听。一次保存可能产生多个文件事件，回调应能处理重复更新。`StopWatching()` 会等待正在执行的监听回调结束，之后可以再次调用 `Watch()`。

`Load()` 按注册顺序逐文件发布，遇到第一个错误就返回。手动加载和热加载遵循相同规则：文件读取、解析或结构体解码失败时，保留该文件上次成功的配置，不调用变更监听器，并通知已注册的通知处理器。此前已成功加载的其他文件不会回滚。

### 绑定配置到结构体
```go
import (
	"fmt"
	"github.com/ace-zhaoy/gviper"
)

type LogConfig struct {
	Type  string `json:"type"`
	Level string `json:"level"`
}

func main() {
	// 当前目录下的 app.yaml、database.json、log.toml 三个文件
	config := gviper.NewConfig(".", "app", "database.json", "log.toml")

	// 绑定结构体
	var lc LogConfig
	config.Bind("log", &lc)

	// 加载配置文件
	if err := config.Load(); err != nil {
		panic(err)
	}
	
	// 读取配置项
	fmt.Println("Log Level:", lc.Level)
}
```

绑定对象应只包含配置数据，锁等运行时状态应单独保存。每次解码都以首次解码前结构体中的值为默认值，删除的字段不会残留上一次的配置。监听期间不要在其他 goroutine 直接读取绑定的结构体；可改用 `config.GetString("log.level")` 等方法，或在 `BindAndListen` 的回调中用 `atomic.Value` 发布只读副本（见 [Go 示例](example_test.go)）。查询返回的 map、切片和 `Sub()` 视图也应当只读使用。

### 注册配置变更监听器
```go
import (
	"fmt"
	"github.com/ace-zhaoy/gviper"
	"github.com/spf13/viper"
)

func main() {
	// 当前目录下的 app.yaml、database.json、log.toml 三个文件
	config := gviper.NewConfig(".", "app", "database.json", "log.toml")

	config.OnChange("database", func(viper *viper.Viper) error {
		fmt.Println("database config changed!")
		fmt.Println("database init success!")
		return nil
	})

	// 加载配置文件
	if err := config.Load(); err != nil {
		panic(err)
	}

	// 监听配置文件变化
	config.Watch()
	defer config.StopWatching()
}
```

变更监听器在该文件发布后同步执行，首次 `Load()` 也会调用。传入的 `*viper.Viper` 仅代表本次加载，不会跟随后续更新。监听器返回错误会触发通知，但不会撤销已经发布的值。同一文件的加载和回调串行执行，不同文件的回调可能并发执行。不要在监听器内递归调用同一实例的 `Load()`，也不要在监听器或通知回调内调用 `StopWatching()`。

### 注册通知机制
```go

import (
	"fmt"
	"github.com/ace-zhaoy/gviper"
)

type MyNotification struct{}

func (m *MyNotification) Notify(configName string, err error) {
	// 配置热更新失败
	fmt.Printf(" Config %s reload failed: %v\n", configName, err)
}

func main() {
	// 当前目录下的 app.yaml、database.json、log.toml 三个文件
	config := gviper.NewConfig(".", "app", "database.json", "log.toml")

	notification := &MyNotification{}
	config.RegisterNotification(notification)

	if err := config.Load(); err != nil {
		panic(err)
	}

	// 监听配置文件变化
	config.Watch()
	defer config.StopWatching()
}

```

### 环境变量自动绑定
`AutomaticEnv()` 作用于 `Config` 的查询，不会覆盖已发布的同名文件值，也不改变结构体的解码来源。

```go
import (
	"fmt"
	"github.com/ace-zhaoy/gviper"
)

func main() {
	// 当前目录下的 app.yaml、database.json、log.toml 三个文件
	config := gviper.NewConfig(".", "app", "database.json", "log.toml")

	// 自动绑定环境变量
	config.AutomaticEnv()

	if err := config.Load(); err != nil {
		panic(err)
	}
	fmt.Println(config.GetString("HOME"))
}
```

### 通过 Option 初始化
```go
import (
	"github.com/ace-zhaoy/gviper"
)

func main() {
	// 当前目录下的 app.ini、database.json、log.toml 三个文件
	config := gviper.NewConfigWithOptions(
		gviper.WithConfigPath("."),
		gviper.WithDefaultConfigType("ini"),
	)
	
	// app.ini、database.json、log.toml
	config.Register("app", "database.json", "log.toml")

	if err := config.Load(); err != nil {
		panic(err)
	}

	// 监听配置文件变化
	config.Watch()
	defer config.StopWatching()
}
```