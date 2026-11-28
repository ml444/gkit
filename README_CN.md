# gkit

[全面优化实施记录与新 API 迁移示例](docs/optimization/2026-11-19-migration.md)

[English](README.md)


gkit是一个集成`HTTP`和`GRPC`通信协议的微服务框架，易用性为目标，封装许多日常WEB开发的组件及工具以提高开发体验，
配合`gctl`工具，可以快速的生成项目的基础代码，从而开发人员可以更专注于业务逻辑开发。

## protoc插件

gkit的宗旨是尽可能的使用protobuf来定义和设计接口，通过以下的多个protoc插件来实现大部分代码的自动生成：

- [**protoc-gen-go-errcode**](https://github.com/ml444/gkit/tree/master/cmd/protoc-gen-go-errcode): 生成错误码和错误信息，可以根据错误码自动获取错误信息和http状态码，支持多语言配置。
- [**protoc-gen-go-field**](https://github.com/ml444/gkit/tree/master/cmd/protoc-gen-go-field): 生成message的字段名称常量和DB的列名。可用前缀、后缀或正则表达式来筛选需要生成字段常量的message。
- [**protoc-gen-go-gorm**](https://github.com/ml444/gkit/tree/master/cmd/protoc-gen-go-gorm): 生成gorm的model，通过proto扩展的方式定义了字段的gorm tag，以及json和bytes类型字段的序列化和反序列化方法。
- [**protoc-gen-go-http**](https://github.com/ml444/gkit/tree/master/cmd/protoc-gen-go-http): 生成 HTTP 路由与 handler（详见 [插件 README](cmd/protoc-gen-go-http/README.md)）。通过 `pluck.proto` 扩展支持上传/下载。默认 `omitempty=true` 时，没有 `google.api.http` 注解的 proto 不会生成 `*_http.pb.go`。
- [**protoc-gen-go-validate**](https://github.com/ml444/gkit/tree/master/cmd/protoc-gen-go-validate): 生成参数校验的方法，可以根据`v.proto`定义的规则来校验参数。调用中间件`validation.Validator`
  来启动检验。

**安装protoc插件**

```shell
$ go get -u github.com/ml444/gkit/cmd/protoc-gen-go-errcode \
    github.com/ml444/gkit/cmd/protoc-gen-go-field \
    github.com/ml444/gkit/cmd/protoc-gen-go-gorm \
    github.com/ml444/gkit/cmd/protoc-gen-go-http \
    github.com/ml444/gkit/cmd/protoc-gen-go-validate
```

## <a name="complete_example"></a>完整proto示例

**protoc插件的使用示例**：

```protobuf
syntax = "proto3";

package user;

option go_package = "pkg/user";

import "v/v.proto";
import "err/err.proto";
import "orm/orm.proto";
import "pluck/pluck.proto";
import "dbx/pagination/pagination.proto";
import "google/api/annotations.proto";


service user {
    rpc CreateUser (CreateUserReq) returns (CreateUserRsp){
        option (google.api.http) = {
            post: "/v1/user"
            body: "*"
        };
    };
    rpc UpdateUser (UpdateUserReq) returns (UpdateUserRsp){
        option (google.api.http) = {
            put: "/v1/user"
            body: "*"
        };
    };
    rpc DeleteUser (DeleteUserReq) returns (DeleteUserRsp){
        option (google.api.http) = {
            delete: "/v1/user/{id}"
        };
    };
    rpc GetUser (GetUserReq) returns (GetUserRsp){
        option (google.api.http) = {
            get: "/v1/user/{id}"
        };
    };
    rpc ListUser (ListUserReq) returns (ListUserRsp){
        option (google.api.http) = {
            get: "/v1/user"
        };
    };

    rpc Upload (UploadReq) returns (UploadRsp){
        option (google.api.http) = {
            post: "/v1/storage/upload"
            body: "file_data"
        };
        option (pluck.request) = {
            default_headers: {          // 设置默认的请求头
                content_type: "application/octet-stream"   
            }
            headers_to: "file_info"     // 将请求头提取到file_info结构体中
        };
    };

    rpc Download (DownloadReq) returns (DownloadRsp){
        option (google.api.http) = {
            post: "/v1/storage/download"
            body: "*"
        };
        option (pluck.response) = {
            default_headers: {          // 设置默认的响应头
                content_type: "application/vnd.openxmlformats"
                access_control_expose_headers: "Content-Disposition"
            }
            headers_from: "headers"     // 将headers结构体中的字段设置到http响应头中
            body_from: "data"           // 将data字段设置到http响应体中
        };
    };
}

// range of error codes: [102000, 102999]
enum ErrCode {
    option (err.lower_bound) = 102000;
    option (err.upper_bound) = 102999;

    Success = 0;
    ErrIllegalParam = 102000  [(err.detail) = {status:400, message:"非法参数", polyglot: ["zh=非法参数", "en=Illegal parameters"]}];
    ErrParamRequired = 102001 [(err.detail) = {status:400, message:"缺失参数", polyglot: ["zh=缺失参数", "en=Missing parameters"]}];
    ErrNotFoundUser = 102002  [(err.detail) = {status:404, message:"未找到用户", polyglot: ["zh=未找到用户", "en=Record not found"]}];
}


message ModelUser {
    option (orm.enable) = true;
    option (orm.table_name) = "user";

    uint64 id = 1           [(orm.tags) = {comment: "主键", primary_key: true}];
    uint32 created_at = 101 [(orm.tags) = {comment: "创建时间"}];
    uint32 updated_at = 102 [(orm.tags) = {comment: "更新时间"}];
    uint32 deleted_at = 103 [(orm.tags) = {comment: "删除时间"}];
    string nick_name = 2    [(orm.tags) = {type: "varchar(50)", indexs: ["idx_age_name,priority:2"], comment: "昵称"}];
    string real_name = 3    [(orm.tags) = {type: "varchar(80)", comment: "真实姓名"}];
    string phone = 4        [(orm.tags) = {type: "varchar(25)", unique_indexs: "uidx_phone", not_null: true, comment: "名称"}];
    uint32 age = 5          [(orm.tags) = {type: "int", indexs: ["idx_age_name,priority:1"], comment: "年龄"}];
    uint32 sex = 6          [(orm.tags) = {type: "tinyint", comment: "性别"}];
    string email = 9        [(orm.tags) = {type: "varchar(255)", unique_indexs: "uidx_email", comment: "邮箱"}];
    string avatar = 10      [(orm.tags) = {type: "varchar(255)", comment: "头像"}];
}

message CreateUserReq {
    ModelUser data = 1 [(v.rules).message.required = true];     // 验证该结构体必须传值
}
message CreateUserRsp {
    ModelUser data = 1;
}

message UpdateUserReq {
    uint64 id = 1       [(v.rules).uint64.gt = 0];              // 验证ID值必须大于0
    ModelUser data = 2  [(v.rules).message.required = true];    // 验证ModelUser必须传值
}
message UpdateUserRsp {
    ModelUser data = 1;
}

message DeleteUserReq {
    uint64 id = 1                   [(v.rules).uint64.gte = 1];             // 验证id大于0
    // repeated uint64 id_list = 2  [(v.rules).repeated.min_items = 1];     // 验证最少传入一个ID
}
message DeleteUserRsp {}

message GetUserReq {
    uint64 id = 1       [(v.rules).uint64.gte = 1];          // 验证ID值必须大于等于1
}
message GetUserRsp {
    ModelUser data = 1;
}

message ListUserReq {
    repeated uint64 id_list = 1 [(v.rules).repeated.unique = true];                 // 校验数组内部的元素不能重复
    optional string name = 2    [(v.rules).string = {min_len: 1, max_len: 50}];     // 校验字符串长度大于等于1，小于等于50
    optional string phone = 3   [(v.rules).string = {pattern: "\\d+", min_len:6, max_len: 25}];     // 校验字符串长度大于等于6，小于等于25，并且符合正则表达式
    optional string email = 4   [(v.rules).string.email = true];        // 校验是否是邮箱的格式
    pagination.Pagination pagination = 5;
}
message ListUserRsp {
    pagination.Pagination pagination = 1;
    repeated ModelUser list = 2;
}

message UploadReq {
    message FileInfo {
        // @desc: 文件名称
        string file_name = 1;
        // @desc: 文件后缀
        string file_suffix = 2;
    }
    FileInfo file_info = 1;
    // @desc: 上传的文件内容
    bytes file_data = 2;
}
message UploadRsp {
    string url = 1;
    uint32 size = 2;
}


message DownloadReq {
    string filename = 1;
}
message DownloadRsp {
    map<string, string> headers = 1;
    bytes data = 2;
}
```

```shell
$ protoc --go_out=. \
       --go-grpc_out=. \
       --go-http_out=. \
       --go-field_out=. \
       --go-errcode_out=. \
       --go-validate_out=. \
        --proto_path=/your/path/gctl-templates/protos \
       user.proto
$ tree
.
├── user.pb.go
├── user.proto
├── user_errcode.pb.go
├── user_field.pb.go
├── user_grpc.pb.go
├── user_http.pb.go
├── user_orm.pb.go
└── user_validate.pb.go
```

```
import "v/v.proto";
import "err/err.proto";
import "orm/orm.proto";
import "pluck/pluck.proto";
import "dbx/pagination/pagination.proto";
```

proto内部import是引用了`gctl-templates/protos/gkit`,
如果你把这些导入文件放在其他地方，你可以修改为`import "your/path/xxx.proto`

## gkit项目结构介绍

```
.
├── cmd
│   ├── protoc-gen-go-errcode
│   ├── protoc-gen-go-field
│   ├── protoc-gen-go-gorm
│   ├── protoc-gen-go-http
│   └── protoc-gen-go-validate
├── config
├── dbx
├── errorx
├── log
├── middleware
│   ├── general
│   ├── logging
│   ├── ratelimit
│   ├── recovery
│   ├── trace
│   └── validate
├── optx     
├── pkg
│   ├── auth
│   ├── env
│   ├── header
│   ├── routine
│   └── tracing
├── transport
├── go.mod
└── go.sum
```

- **cmd**: protoc插件
- **config**: 配置模块，通过结构体tag来定义配置项的读取方式，支持从命令行、环境变量、yaml、json、toml等方式来获取的配置信息。
- **errorx**: 错误处理模块，封装了日常开发中的错误处理方式，支持自定义错误码和错误信息，支持根据错误码自动获取错误信息和http状态码。
- **dbx**: 基于gorm进行二次封装的数据库模块，封装了查询的链式方法(Eq\In\Like...)，支持软删除和分页查询。
- **optx**: 定义了列表数据的条件筛选方式，对列表查询的两种（枚举和指针）传参方式封装了其处理方法；并封装了其处理器模块。
- **log**: 日志模块，定义了日志接口，可以自定义日志实现。把gorm的日志输出也封装了起来，统一输出到指定的logger。
- **middleware**: 中间件模块, 主要包含了请求和响应日志、限流、恢复、跟踪、参数校验等中间件。
- **transport**: 通信传输模块，主要包含了http和grpc的传输模块。
- **pkg**: 公共模块，包含了一些基础的工具类，如：认证、环境判断、请求头、协程安全处理、链路追踪等。

## 核心模块说明

### errorx

错误处理模块，主要包含以下几个功能：

- 注册错误码和错误信息
- 封装错误码、错误信息、错误详情与 cause 链（errors.Unwrap）
- 可根据自定义错误码自动获取错误信息和http状态码
- 可以设置多语言错误信息，根据请求头的`Accept-Language`来返回对应的错误信息
- 根据自定义错误码判断是否为指定的错误码
- 根据GRPC的错误码转化为http状态码
- 根据http状态码转化为GRPC的错误码

可以通过在proto文件中定义错误码和错误信息，然后通过 errorx.RegisterError() 注册错误码和错误信息，
  然后通过`errorx.New()`等方法实例化`Error`对象。在请求返回错误时会返回对应的http状态码和错误信息。

```protobuf
syntax = "proto3";

package user;

import "err/err.proto";     // 源文件: github.com/ml444/gkit/cmd/protoc-gen-go-errcode/err/err.proto

// range of error codes: [102000, 102999]
enum ErrCode {
    option (err.lower_bound) = 101000;
    option (err.upper_bound) = 101999;

    Success = 0;
    ErrIllegalParam = 102000 [(err.detail) = {status:400, message:"无效参数", polyglot: ["zh=无效参数", "en=Invalid parameters"]}];
    ErrParamRequired = 102001 [(err.detail) = {status:400, message:"缺失参数", polyglot: ["zh=缺失参数", "en=Missing parameters"]}];
    ErrNotFoundUser = 102002 [(err.detail) = {status:404, message:"未找到用户", polyglot: ["zh=未找到用户", "en=Record not found"]}];
    // or 不配置多语言信息，默认使用message的内容
    // ErrIllegalParam = 102000 [(err.detail) = {status:400, message:"非法参数"}];
    // ErrParamRequired = 102001 [(err.detail) = {status:400, message:"缺失参数"}];
    // ErrNotFoundUser = 102002 [(err.detail) = {status:404, message:"未找到用户"}];
}
```


```shell
$ protoc --go_out=. --go-errcode_out=. user.proto
$ tree
.
├── user.pb.go
├── user.proto
└── user_errcode.pb.go
```

```go
package main

import (
	"context"
	"github.com/ml444/gkit/errorx"
	"gitlab.xxx.com/mygroup/myproject/pkg/user"
)

type UserService struct {
	user.UnsafeUserServer
}

func NewUserService() UserService {
	return UserService{}
}
func (s *UserService) GetUser(ctx context.Context, req *user.GetUserReq) (*user.GetUserRsp, error) {
	if req.Id == 0 {
		return nil, errorx.New(user.ErrParamRequired) 
        // 如果存在请求头: `Accept-Language: en` 
        // 返回英文的错误信息: {"status": 400, "code": 102001, "message": "Missing parameters"}
        // 如果存在请求头: `Accept-Language: zh` 
        // 返回中文的错误信息: {"status": 400, "code": 102001, "message": "缺失参数"}
	}
	// do something

	// if not found user
	return nil, errorx.New(user.ErrNotFoundUser) 
    // 如果存在请求头: `Accept-Language: en` 
    // 返回英文的错误信息: {"status": 404, "code": 102002, "message": "The user was not found"}
    // 如果存在请求头: `Accept-Language: zh` 
    // 返回中文的错误信息: {"status": 404, "code": 102002, "message": "未找到用户"}
}

func main() {
	errorx.RegisterError(user.ErrCodeMap)
	// pass
}
```

### dbx

基于 SQL Builder 内核的数据库访问层，默认通过 `dbx/gorm` 驱动 GORM。核心 `dbx` 包不依赖 GORM；GORM 专有方法（`Preload`、`Clauses`、deferred join 分页）在 `dbx/gorm` 中。

- 封装增删改查，链式方法（Eq、Gt、Lt、In、NotIn、Between…），软删除与分页。
- `QueryOpts` 处理复杂列表查询。
- 可自定义 NotFound 错误码。
- `dbx/pagination` 分页查询。

基础使用：

```go
package main

import (
	"gorm.io/driver/mysql"
	"gorm.io/gorm"

	"github.com/ml444/gkit/dbx"
	gormdriver "github.com/ml444/gkit/dbx/gorm"
	"github.com/ml444/gkit/dbx/pagination"
)

type ModelUser struct {
	Id        uint64 `gorm:"comment:主键;primarykey"`
	CreatedAt uint32 `gorm:"comment:创建时间"`
	UpdatedAt uint32 `gorm:"comment:更新时间"`
	DeletedAt uint32 `gorm:"comment:删除时间"`
	Name      string `gorm:"type:varchar(50);comment:名称;index:idx_age_name,priority:2"`
	Phone     string `gorm:"not null;type:varchar(25);comment:名称;uniqueIndex:uidx_phone"`
	Age       uint32 `gorm:"type:int;comment:年龄;index:idx_age_name,priority:1"`
	Sex       uint32 `gorm:"type:tinyint;comment:性别"`
	Email     string `gorm:"type:varchar(255);comment:邮箱;uniqueIndex:uidx_email"`
	Avatar    string `gorm:"type:varchar(255);comment:头像"`
}

var gdb *gorm.DB

func getConn() dbx.Conn {
	return gormdriver.NewConn(gdb)
}

func main() {
	var err error
	gdb, err = gorm.Open(mysql.Open("dsn"), &gorm.Config{})
	if err != nil {
		panic(err)
	}

	scope := dbx.NewScope(getConn(), &ModelUser{})
	err = scope.Create(&ModelUser{Name: "test", Age: 18})
	err = scope.Eq("id", 1).Update(&ModelUser{Name: "test2", Age: 20})
	err = scope.In("id", []uint64{1, 2, 3}).Delete()

	var user ModelUser
	err = scope.Eq("id", 1).First(&user)

	var users []*ModelUser
	err = scope.LikePrefix("name", "test").Lte("age", 25).Limit(10).Offset(0).Find(&users)
	pag, err := scope.LikePrefix("name", "test").Lte("age", 25).PaginateQuery(&pagination.Pagination{Page: 1, Size: 10}, &users)

	repo := dbx.NewT[ModelUser](getConn, dbx.SetNotFoundErrCode(404))
	_ = repo
}
```

#### 从旧版 API 迁移（v2 破坏性变更）

| 旧写法 | 新写法 |
|--------|--------|
| `dbx.NewScope(db, model)` | `dbx.NewScope(gormdriver.NewConn(db), model)` |
| `dbx.NewT[M](func() *gorm.DB)` | `dbx.NewT[M](func() dbx.Conn)` |
| `dbx.TxGo(ctx, db, func(tx *gorm.DB)…)` | `gormdriver.TxGo(ctx, gormdriver.NewConn(db), func(tx *gorm.DB)…)` |
| `dbx.RunTxItems(ctx, db, items…)` | `dbx.RunTxItems(ctx, gormdriver.NewConn(db), items…)` |
| `scope.Preload` / `scope.Clauses` | `gormdriver.NewGormScope(tx, model).Preload` / `.Clauses` |
| `TxItem.Preload(tx *gorm.DB)` | `TxItem.Preload(d dbx.Driver)`，需要时用 `gormdriver.RawDB(d)` |
| 事务内 `dbx.NewScope(tx, m)` | `dbx.NewScope(gormdriver.TxConn(tx), m)` 或 `gormdriver.NewGormScope(tx, m)` |

`dbx/gorm` 辅助函数：

- `NewConn(*gorm.DB) dbx.Conn` — 包装连接池
- `TxConn(*gorm.DB) dbx.Conn` — 包装事务连接
- `NewGormScope(tx, model) *GormScope` — GORM 链式扩展
- `TxGo(ctx, conn, func(*gorm.DB) error)` — 仍使用 raw GORM 回调时的便捷事务
- `RawDB(dbx.Driver) (*gorm.DB, bool)` — 解包底层 GORM

#### 分页查询

分页查询的参数和结果返回，都是通过`pagination.Pagination`来定义的，可以根据实际情况来选择不同分页方式。
分页查询也有两种使用方式：

1. 通过指定页数和每页数量来查询。
2. 滚动翻页查询，这种方式适合于大数据量的查询。

_**注意**_：分页查询时可以在第二页之后调用`skip_count`参数来节约数据库的性能，当然这需要前端工程师缓存首次拿到的总数。

分页的数据库查询可以使用`Scope.PaginateQuery()`方法，内部调用了`Count()`和`Find()`。

**分页方式的proto定义**：

```protobuf
syntax = "proto3";
import "dbx/pagination/pagination.proto";
/*
message Paginate {
  uint32 page = 1;
  uint32 size = 2;
  int64 total = 5;
  bool skip_count = 6;
}
 */

message ListUserReq {
    pagination.Pagination pagination = 1;   // 指定页数和每页数量 
}

message ListUserRsp {
    pagination.Pagination pagination = 1;
}
```

**滚动方式的proto定义**：

```protobuf
syntax = "proto3";
import "dbx/pagination/pagination.proto";
message ListUserReq {
    pagination.Scroll scroll = 1;     // 滚动翻页查询
}
message ListUserRsp {
    repeated ModelUser list = 2;
}
```

### optx

过滤筛选查询模块，有两种方式（枚举和指针）来定义列表的过滤查询参数。而且都封装相应的处理器`Processor`和对应的处理参数的方法，规范化处理列表查询参数。

本模块封装了两种列表参数筛选查询方式，一种是通过`optx.Options`来定义查询参数，另一种是直接定义指针参数来查询。
具体使用哪种方式，可以根据实际情况来选择，如果是对外隐蔽查询参数的API，可以使用`optx.Options`来定义查询参数，
这样可以更好地控制查询参数，并对参数含义具备隐蔽性，因为代表其参数的是枚举值。
如果一般情况或者需要传递零值的场景，可以直接定义指针参数来查询，这种方式直接。

**枚举方式定义查询参数**：
TODO: 我觉得这种方式应该不会有人喜欢，如果有人喜欢我会考虑实现一个proto插件来生成这种代码。

```protobuf
syntax = "proto3";
import "optx/optx.proto";
message ListUserReq {
    enum ListOpt {
        ListOptNil = 0;
        // @valueType: uint64List
        ListOptIdList = 1;
        // @valueType: string
        ListOptLikeName = 2;
        // @valueType: string
        ListOptPhone = 4;
    }
    // @ref_to: ListUserReq.ListOpt
    optx.Options list_option = 1;
}
message ListUserRsp {
    repeated ModelUser list = 2;
}
```

```go
package main

import (
	"context"
	"github.com/ml444/gkit/optx"
	"gitlab.xxx.com/mygroup/myproject/pkg/user"
)

type UserService struct {
	user.UnsafeUserServer
}

func NewUserService() UserService {
	return UserService{}
}

func (s *UserService) ListUser(ctx context.Context, req *user.ListUserReq) (*user.ListUserRsp, error) {
	var users []*ModelUser
	scope := getDBScope()
	err := optx.NewProcessor().
		AddUint64List(user.ListUserReq_ListOptIdList, func(valList []uint64) error {
			scope.In("id", valList)
			return nil
		}).
		AddString(user.ListUserReq_ListOptLikeName, func(val string) error {
			scope.Like("name", val)
			return nil
		}).
		AddString(user.ListUserReq_ListOptPhone, func(phone string) error {
			scope.Eq("phone", phone)
			return nil
		}).
		Process(req.ListOption) // OR: ProcessOptions(req.ListOption)
	if err != nil {
		return nil, err
	}
	err = scope.Find(&users)
	if err != nil {
		return nil, err
	}
	// do something
	return &user.ListUserRsp{List: users}, nil
}
```

**指针方式定义查询参数**：

```protobuf
message ListUserReq {
    repeated uint64 id_list = 1;
    optional string like_name = 2;
    optional string phone = 3;
}
message ListUserRsp {
    repeated ModelUser list = 2;
}
```

```go
package main

import (
	"context"
	"github.com/ml444/gkit/optx"
	"gitlab.xxx.com/mygroup/myproject/pkg/user"
)

type UserService struct {
	user.UnsafeUserServer
}

func NewUserService() UserService {
	return UserService{}
}

func (s *UserService) ListUser(ctx context.Context, req *user.ListUserReq) (*user.ListUserRsp, error) {
	var users []*user.ModelUser
	scope := dbUser.Scope()
	err := optx.NewProcessor().
		AddHandle(user.FieldIdList, func(val interface{}) error {
			scope.In(user.DbFieldId, val)
			return nil
		}).
		AddHandle(user.FieldLikeName, func(val interface{}) error {
			scope.Like(user.DbFieldName, val.(string))
			return nil
		}).
		AddHandle(user.FieldPhone, func(val interface{}) error {
			scope.Eq(user.DbFieldPhone, val)
			return nil
		}).
		Process(req)  // OR: ProcessStruct(req)
	if err != nil {
		return nil, err
	}
	err = scope.Find(&users)
	if err != nil {
		return nil, err
	}
	return &user.ListUserRsp{List: users}, nil
}
```

[proto的ListUser示例](#complete_example)，包含了数据库查询，过滤筛选和分页功能：

```go
package main

import (
	"context"

	"github.com/ml444/gkit/dbx"
	"github.com/ml444/gkit/log"
	"github.com/ml444/gkit/optx"

	"gitlab.xxx.com/xxx/internal/db"
	"gitlab.xxx.com/xxx/pkg/user"
)

type UserService struct {
	user.UnsafeUserServer
}

func NewUserService() UserService {
	return UserService{}
}

/*
...省略其他代码...
*/

func (s UserService) ListUser(ctx context.Context, req *user.ListUserReq) (*user.ListUserRsp, error) {
	var rsp user.ListUserRsp

	scope := dbx.NewScope(db.DB(), &user.ModelUser{})
	err := optx.NewProcessor().
		AddHandle(user.FieldIdList, func(val interface{}) error {
			scope.In(user.DbFieldId, val)
			return nil
		}).
		AddHandle(user.FieldName, func(val interface{}) error {
			scope.Like(user.DbFieldNickName, val.(string))
			return nil
		}).
		AddHandle(user.FieldPhone, func(val interface{}) error {
			scope.Eq(user.DbFieldPhone, val)
			return nil
		}).
		Process(req)

	// do something...
	rsp.Paginate, err = scope.PaginateQuery(req.Paginate, &rsp.List)
	if err != nil {
		log.Errorf("err: %v", err)
		return nil, err
	}
	return &rsp, nil
}
```

### log

日志模块，主要包含以下几个功能：

- 定义了日志接口，可以自定义日志实现， 默认使用`os.stdout`输出
- 自定义gorm的日志输出，与自定义的日志实现结合，一起输出指定位置。

直接使用：

```go
package main

import (
	"github.com/ml444/gkit/log"
)

func main() {
	log.Debug("this is debug")
	log.Info("this is info")
	log.Warn("this is warn")
	log.Error("this is error")
	log.Fatal("this is error")

	name := "foo"
	log.Debugf("hi, %s! this is debug", name)
	log.Infof("hi, %s! this is info", name)
	log.Warnf("hi, %s! this is warn", name)
	log.Errorf("hi, %s! this is error", name)
	log.Fatalf("hi, %s! this is fatal", name)
}
```
可以搭配glog进行各种灵活的输出，如文件输出、流传输、Syslog、控制台标准输出等。
使用[glog](https://github.com/ml444/glog)的日志文件存储示例:

```go
package main

import (
	"github.com/ml444/gkit/log"
	glog "github.com/ml444/glog"
)

// InitLogger 简单配置
func InitLogger(debug bool) error {
    opts := []glog.OptionFunc{
        glog.SetLoggerName("serviceName"),
        glog.SetWorkerConfigs(glog.NewDefaultTextFileWorkerConfig("./logs")),
    }
    if debug {
        opts = append(opts, glog.SetLoggerLevel(glog.DebugLevel))
    }
	err := glog.InitLog(opts...)
	if err != nil {
		return err
	}
	log.SetLogger(glog.GetLogger())
	return nil
}

// InitLogger 详细配置：
func InitLogger() error {
  return glog.InitLog(
    glog.SetLoggerName("serviceName"),   // 可选
    glog.SetWorkerConfigs(
      glog.NewWorkerConfig(glog.InfoLevel, 1024).SetFileHandlerConfig(
        glog.NewDefaultFileHandlerConfig("logs").
          WithFileName("text_log").       // 另外指定文件名
          WithFileSize(1024*1024*1024).   // 1GB
          WithBackupCount(12).            // 保留的日志文件数量
          WithBulkSize(1024*1024).        // 批量写入硬盘的大小
          WithInterval(60*60).            // 日志按每小时滚动切割
          WithRotatorType(glog.FileRotatorTypeTimeAndSize),
      ).SetJSONFormatterConfig(
        glog.NewDefaultJSONFormatterConfig().WithBaseFormatterConfig(
          glog.NewDefaultBaseFormatterConfig().
            WithEnableHostname().       // 记录服务器的hostname
            WithEnableTimestamp().      // 记录时间戳
            WithEnablePid().            // 记录进程ID
            WithEnableIP(),             // 记录服务器IP
        ),
      ),
    ),
  )
}

func main() {
	// 初始化日志
	err := InitLogger(true)
	if err != nil {
		println(err.Error())
		return
	}

	log.Debug("this is debug")
	log.Info("this is info")
	log.Warn("this is warn")
	log.Error("this is error")
	log.Fatal("this is error")

	name := "foo"
	log.Debugf("hi, %s! this is debug", name)
	log.Infof("hi, %s! this is info", name)
	log.Warnf("hi, %s! this is warn", name)
	log.Errorf("hi, %s! this is error", name)
	log.Fatalf("hi, %s! this is fatal", name)
}
```

#### 主流日志库适配

gkit 提供独立子包，将常用日志库桥接为 `log.Logger`，接入时无需替换现有日志框架。各子包按需引入，不会增加根模块的第三方依赖。

| 子包 | 依赖 |
|------|------|
| `github.com/ml444/gkit/log/slog` | 标准库 `log/slog` |
| `github.com/ml444/gkit/log/zap` | `go.uber.org/zap` |
| `github.com/ml444/gkit/log/logrus` | `github.com/sirupsen/logrus` |
| `github.com/ml444/gkit/log/zerolog` | `github.com/rs/zerolog` |
| `github.com/ml444/gkit/log/glog` | `github.com/ml444/glog` |

统一 API：`New(underlying, opts...)`，可选 `WithSyncGkitLevel(true)` 让 `log.SetLogLevel()` 作为额外过滤层，可选 `WithLoggerName(name)`。

```go
// zap 示例
import (
    "github.com/ml444/gkit/log"
    gkitzap "github.com/ml444/gkit/log/zap"
    "go.uber.org/zap"
)

z, _ := zap.NewProduction()
log.SetLogger(gkitzap.New(z, gkitzap.WithSyncGkitLevel(true)))
```

```go
// slog 示例
import (
    "log/slog"
    "os"

    "github.com/ml444/gkit/log"
    gkitslog "github.com/ml444/gkit/log/slog"
)

h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})
log.SetLogger(gkitslog.New(slog.New(h)))
```

```go
// glog 适配器（推荐）
import (
    "github.com/ml444/gkit/log"
    gkitglog "github.com/ml444/gkit/log/glog"
    glog "github.com/ml444/glog"
)

lg, err := gkitglog.NewFromInit(
    glog.SetLoggerName("service"),
    glog.SetWorkerConfigs(glog.NewDefaultStdoutWorkerConfig()),
)
if err != nil {
    panic(err)
}
log.SetLogger(lg)
```

> **注意**：gkit 默认 `DefaultLogger.Fatal` **不会**终止进程；接入 zap / logrus / zerolog / slog / glog 适配器后，`log.Fatal` 将遵循各库原生语义，**可能调用 `os.Exit`**。

### middleware

gkit 提供 **Service** 中间件（`middleware.Middleware`，用于 httpx/grpcx 生成的 Handler）和 **HTTP** 中间件（`middleware.HttpMiddleware`，用于路由层）。

**Service 中间件**：`response`（错误/空响应/包装）、`recovery`、`tracing`、`requestid`、`ratelimit`、`auth`、`validate`、`logging`、`circuitbreaker`、`timeout`、`bodylimit`、`metrics`、`retry`、`idempotency`。

**HTTP 中间件**：`cors`、`security`、`gzip`、`logging`（含 HTTP 访问日志）、`csrf`、`ipfilter`、`response.WrapHttpResponse`。

**推荐顺序**

- Service：`recovery` → `tracing` → `requestid` → `ratelimit` → `auth` → `validate` → 业务 → `logging` → `response.WrapError` → `response.WrapResponse`
- HTTP：`requestid` → `tracing` → `security` → `cors` → `gzip` → `logging.HTTPMiddleware` → `response.WrapHttpResponse`

```go
package main

import (
	"time"

	"github.com/ml444/gkit/middleware/logging"
	"github.com/ml444/gkit/middleware/ratelimit"
	"github.com/ml444/gkit/middleware/recovery"
	"github.com/ml444/gkit/middleware/requestid"
	"github.com/ml444/gkit/middleware/response"
	"github.com/ml444/gkit/middleware/tracing"
	"github.com/ml444/gkit/middleware/validate"
	"github.com/ml444/gkit/transport/httpx"
)

func main() {
	httpx.NewServer(
		httpx.Address(":5050"),
		httpx.SetHTTPMiddlewares(
			requestid.HTTPMiddleware(),
			tracing.HTTPMiddleware(),
			response.WrapHttpResponse(),
		),
		httpx.Middleware(
			recovery.Recovery(),
			tracing.Server(),
			requestid.Server(),
			ratelimit.FrequencyLimit(
				&ratelimit.LimitCfg{
					Kind:  ratelimit.MatchKindAll,
					Freqs: []*ratelimit.Frequency{{Period: time.Second, Limit: 100}},
				},
			),
			logging.LogRequest(),
			response.WrapError(),
			validate.Validator(),
		),
	)
}
```

分布式限流：可选子模块 `middleware/ratelimit/redis`，key 格式 `gkit:rl:{service}:{path}:{windowMs}`。见 [middleware/OPTIONAL.md](middleware/OPTIONAL.md)。
Prometheus：`-tags prometheus` 编译。OTel：`middleware/tracing/otel`。CSRF 默认跳过 Bearer API。

### transport

详见 [transport 使用与迁移说明](transport/README_CN.md)，包含地址、分组、中间件、超时与服务发现的行为约定。

传输模块，主要包含以下几个功能：

- 把http请求核心逻辑转化为grpc的Service方法。
- 封装了http和grpc的中间件，统一中间件的接口。

#### grpcx（gRPC 服务端与客户端）

`grpcx` 封装了 `grpc.Server` / `grpc.ClientConn`，提供 transport 上下文、中间件、健康检查，并通过 [`discovery`](discovery) 模块支持**服务发现**。

**gkit 注册中心（Consul、Etcd、Nacos 等）** — 与 httpx 相同的 `discovery:///` 地址格式：

```go
import (
	"context"

	"github.com/ml444/gkit/discovery"
	"github.com/ml444/gkit/discovery/consul"
	"github.com/ml444/gkit/transport/grpcx"
)

func main() {
	registry, _ := consul.NewConsulRegistry(consulConfig)
	dc := discovery.NewDiscoveryClient(registry)

	// 服务端：Endpoint 可用后注册实例
	srv, _ := grpcx.NewServer(grpcx.Address(":5040"), grpcx.EnableHealth())
	_ = srv.RegisterDiscovery(context.Background(), registry)

	// 客户端：discovery:///服务名
	client, _ := grpcx.NewClient(
		grpcx.WithEndpoint("discovery:///userService"),
		grpcx.WithDiscovery(dc, ""),
	)
	defer client.Close()
	conn := client.Conn() // 配合 protoc 生成的 stub 使用
	_ = conn
}
```

**Istio / Envoy mesh（xDS）** — 独立控制平面，使用 `grpcx/xds` 子包（需配置 `GRPC_XDS_BOOTSTRAP`）：

```go
import "github.com/ml444/gkit/transport/grpcx/xds"

conn, err := xds.NewClient("xds:///your-listener-name")
```

同一 `ClientConn` 不要混用 `discovery:///` 与 `xds:///`；每个连接只选一种发现方式。

### pkg

公共模块，包含了一些基础的工具或功能，主要包含以下几个模块：

- **auth**: 基于jwt的认证模块，主要包含以下几个功能：
    - 生成/解析/验证`access token`和`refresh token`
    - 设置过期时间
    - 自定义claim
- **env**: 用于工作环境的判断，如：是否为开发环境、测试环境、生产环境等
- **header**: 请求头相关的处理及httpHeader与Context的转换
- **routine**: 协程安全封装。使用 `routine.Go(ctx, fn)` 代替裸 `go`，自动捕获 panic 并记录日志；`ctx` 已取消时不启动任务。高并发场景可用 `routine.NewPool(n)` 限制后台协程数（池满阻塞，等待期间 `ctx` 取消则放弃入队）。
- **tracing**: 链路追踪模块，主要包含以下几个功能：
    - 生成链路追踪的`trace id`和`span id`
    - 从http请求头中获取链路追踪的`trace id`和`span id`
    - 设置链路追踪的`trace id`和`span id`到http请求头

