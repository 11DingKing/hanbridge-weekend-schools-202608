# HanBridge 欧洲华文学校协同平台

HanBridge 面向周末华文学校校务协调员、兼职教师和教育复核员，统一管理招生与候补、班级分配、文化交流活动、学生关怀、教师研修和 AI 辅助教材。AI 生成内容只能进入待复核队列，口音、文化刻板印象和版权水印检查完成后才允许课堂使用。

平台使用 Go 1.26、SQLite WAL 和真实 migrations。登录会话持久化、可撤销并有明确过期时间；关键写入带幂等键、乐观版本、事务审计与 outbox 事件。后台 worker 支持取消、退避重试、永久失败登记和优雅停止。

## 核心流程

- 招生与班级：受理儿童或成人申请、锁定班级席位、确认入学、候补回补和取消，容量更新使用事务与乐观并发控制。
- 教材复核：教师提交拼音游戏、历史课铺垫或 AI 素材，复核员记录偏见、水印和适龄性结论后再发布。
- 文化活动：管理奖励日、寻根之旅和书法活动的场地时段与参与名额，冲突预订不会占用资源。
- 学生关怀：记录纪律事件、家庭沟通和后续辅导，敏感状态变化带操作者、请求 ID 和审计事件。
- 教师发展：跟踪兼职教师培训、证书有效期和研习任务，后台 worker 负责提醒、重试和永久失败登记。

## 运行

复制环境变量后执行 "go run ./cmd/server"。默认监听 ":8080"，"GET /healthz" 为存活检查，"GET /readyz" 会检查数据库。演示账号为 "platform_admin/admin-demo-password"、"school_coordinator/coordinator-demo-password"、"weekend_teacher/teacher-demo-password" 和 "education_reviewer/reviewer-demo-password"。

验证命令："go test ./... -count=1"、"go test -race ./... -count=1"、"go vet ./..."、"go build ./..."。
