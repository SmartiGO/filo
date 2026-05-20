# CLAUDE.md

filo 是 SmartMedia 工作空间的 **Go 通用工具/框架库**，被多个子工程复用。

## 项目定位

- 提供稳定、可复用、与业务解耦的基础能力
- **只放通用能力，不放业务逻辑**
- 目标用户：上层业务工程（如 superstrm、reverser）

## 目录结构

```
filo/
├── cache/              # 缓存抽象与实现
├── constants/          # 通用常量
├── context/            # 应用上下文、Bean 容器、生命周期管理
│   └── device/        # 终端设备信息解析
├── flog/              # 日志封装（基于 zap）
├── ioc/di/            # 依赖注入辅助
├── orm/               # ORM 基础模型
├── security/          # 安全相关（token、校验）
└── util/              # 通用工具
```

## 开发约束

### 依赖约束
- 只允许依赖通用第三方库（gin、validator、redis、gorm、zap 等）
- **禁止依赖上层业务工程**，避免循环引用

### API 设计
- 修改对外暴露的类型与函数需考虑向后兼容
- 如需破坏性改动，必须先在上层工程完成过渡适配

### 代码规范
- 通过 `gofmt` 和 `golangci-lint` 验证
- 对外暴露的公共类型与函数需有中文注释

## CI/CD

- `.forgejo/workflows/ci.yml` - 单元测试、lint、编译检查
- `.forgejo/workflows/release.yml` - 版本发布
