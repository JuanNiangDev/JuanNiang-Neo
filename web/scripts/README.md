# 控制台资源维护

在 `web/` 目录运行：

```bash
npm run sync:contributors
```

从主仓库 `JuanNiangDev/JuanNiang-Neo` 同步贡献者列表及头像，更新 `src/data/contributors.json` 与 `public/contributors/`。头像和名单随前端产物打包，关于页不发送 GitHub 请求。发布时可重新执行同步，并将更新后的数据和头像一同提交。
