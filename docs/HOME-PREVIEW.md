# 家里访问 Silver Moon Gate 预览

## 当前入口与边界

项目实际运行于公司 Ubuntu 虚拟机，容器 `prismgate-dev-prismgate-1`，仅发布 `127.0.0.1:4181 → 8080`。预览程序持续运行；客户端临时转发停止后，旧网页地址不代表服务已停止。应用预览转发的具体失效原因尚不能仅凭服务端健康确定。

家里访问沿用 `122.51.28.87:25678` 的公司虚拟机 SSH 入口，远端目标为该虚拟机的 `127.0.0.1:4181`。25678 是 SSH 端口，不是网页端口。无需开放云服务器的额外公网网页端口，也不改项目监听地址。

## 固定 Windows 入口

在家里 Windows PowerShell 运行以下内容，然后保持该窗口打开：

```powershell
while ($true) {
    ssh -N -T -p 25678 -o ExitOnForwardFailure=yes -o ServerAliveInterval=20 -o ServerAliveCountMax=3 -o TCPKeepAlive=yes -o ConnectTimeout=15 -L 127.0.0.1:14181:127.0.0.1:4181 root@122.51.28.87
    Start-Sleep -Seconds 5
}
```

沿用已能登录该虚拟机的 Windows SSH 凭据；不要把密码或私钥写入项目。首次连接若要求确认主机密钥，沿用已经核对的公司虚拟机身份。若现有凭据仅通过其他 SSH 别名/特定私钥配置，可使用下方完整脚本指定原有私钥，不重新生成凭据。

连接建立后，在家里 Windows 的普通浏览器打开：

**http://127.0.0.1:14181/admin/#models**

这个 localhost 属于 Windows。20秒保活、连续3次失败后重建连接，结束后每5秒重试。窗口关闭、Windows休眠或无网络时不可访问；网络恢复且窗口仍运行时继续重试，不承诺瞬间恢复。按 Ctrl+C 停止；不安装服务、不改全局代理、系统电源或现有 SSH 中转配置。

## 可复用脚本

[scripts/preview-home.ps1](../scripts/preview-home.ps1) 是同一连接的完整入口，检查本地端口占用，支持 `-LocalPort 14182` 和 `-IdentityFile`。需先把脚本保存到 Windows，再在对应目录运行：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\preview-home.ps1
```

ExecutionPolicy Bypass 仅作用于本次进程，不修改系统策略。若本地14181已被占用，不停止其他进程；复用已有有效转发，或使用脚本 `-LocalPort 14182` 并相应打开 http://127.0.0.1:14182/admin/#models。

## 验证范围

已检查虚拟机服务、管理页面、前端资源与价格接口；公司反向SSH中转及其健康定时器在线。具体检查结果应以当前任务记录为准。

Windows 端脚本启动和本地浏览器访问需要在用户客户端执行；虚拟机无法代测 Windows 本地端口，也不能据此宣布客户端已恢复。本文件提供固定入口方案，不宣称已修复应用内部临时转发实现。
