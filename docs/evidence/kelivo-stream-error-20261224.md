# Kelivo 流式错误接收核对（2026-12-24）

结论：对本轮模拟的OpenAI兼容响应`data: {"error":{"code":"rate_limit_exceeded","message":"fixture overloaded（请求编号：R001）"}}`后跟`data: [DONE]`，Kelivo v1.3.10源码有明确的流内错误检测、异常传播、失败落库与错误内容展示路径。不能仅凭Silvermoon补发DONE推断Kelivo把该错误当作成功。

## 版本与验证范围

- 官方仓库：https://github.com/Chevey339/kelivo 。核对最新正式版v1.3.10，提交`04979dbdfaf252202356e3efa46a3cba47c83e2b`；客户实际安装版本未知。
- 源码保存在本项目忽略的`.dev/private/kelivo-review-20261224/source/`，没有修改第三方代码或本项目业务实现。
- 本次是静态源码追踪，没有启动Kelivo客户端、没有运行其Dart／Flutter测试，不是Kelivo界面端到端实测。此前PrismGate／Silvermoon模拟链路的实际SSE返回仍是输入依据。
- GitHub元数据直连成功，代码拉取直连较慢，后续使用按命令HTTP代理获取；未更改全局代理或Git配置，没有切换代理节点。

## 同一条响应在Kelivo内的处理

1. `openai_provider.dart:604`将Chat Completions响应交给`decodeSseEvents`。`sse_decode_loop.dart:19`逐事件读取，在将非DONE数据交给普通业务解码器前调用`throwIfInBandStreamError`。
2. `chat_api_helpers.dart:703`解析JSON，`checkInBandResponseError`检查顶层error。`:767`对非空错误对象读取message和code，抛出`HttpException('Provider error (rate_limit_exceeded): fixture overloaded（请求编号：R001）')`。HTTP200不会绕过这一步。
3. 这条错误发生时异常已经抛出，解码循环不再继续到后面的DONE正常结束路径；`chat_api_service.dart:600`继续传播错误，并将本地调用用量状态标为error。
4. `chat_actions.dart:3989`进入流错误处理，`:4111`以`GenerationRunState.failed`保存终态。`:1112`及`:1152`规定本轮还没有可见回答文本时，把错误文本作为消息内容；已有部分回答时保留部分内容并通过错误回调提示。不能把空回答场景的气泡内容规则泛化到已有部分回答场景。
5. 默认自动重试关闭（`auto_retry_options.dart:41`）。客户若开启了自动重试，`retrying_stream.dart:40`会在尚未产出业务chunk、剩余次数及关键词等规则允许时重新发送；错误后面的DONE不会使这个已失败尝试变成成功。客户端重试是新的网络请求，不等于PrismGate内部换Key。

在默认重试关闭、尚无回答文本的前述示例中，用户会得到包含以下信息的错误消息；前缀和排版取决于Dart异常格式及界面处理：

```text
HttpException: Provider error (rate_limit_exceeded):
fixture overloaded（请求编号：R001）
```

该结论仅适用于所查版本与本轮结构化error响应。旧版Kelivo、自定义分支、实际客户端配置、Silvermoon自身的失败统计与真实计费结算没有因此获得验证。

## 关键源码

- [SSE先检查错误再处理DONE](https://github.com/Chevey339/kelivo/blob/04979dbdfaf252202356e3efa46a3cba47c83e2b/lib/core/services/api/stream/sse_decode_loop.dart#L19)
- [结构化error转为异常](https://github.com/Chevey339/kelivo/blob/04979dbdfaf252202356e3efa46a3cba47c83e2b/lib/core/services/api/chat_api_helpers.dart#L767)
- [请求状态标为error](https://github.com/Chevey339/kelivo/blob/04979dbdfaf252202356e3efa46a3cba47c83e2b/lib/core/services/api/chat_api_service.dart#L600)
- [无正文时使用错误消息作为内容](https://github.com/Chevey339/kelivo/blob/04979dbdfaf252202356e3efa46a3cba47c83e2b/lib/features/home/controllers/chat_actions.dart#L1112)
- [保存失败终态](https://github.com/Chevey339/kelivo/blob/04979dbdfaf252202356e3efa46a3cba47c83e2b/lib/features/home/controllers/chat_actions.dart#L4111)
- [默认关闭客户端自动重试](https://github.com/Chevey339/kelivo/blob/04979dbdfaf252202356e3efa46a3cba47c83e2b/lib/core/models/auto_retry_options.dart#L41)
- [客户端重试边界](https://github.com/Chevey339/kelivo/blob/04979dbdfaf252202356e3efa46a3cba47c83e2b/lib/core/services/api/stream/retrying_stream.dart#L40)

用户结论：针对上述已核对的结构化error＋DONE响应，Kelivo能够识别失败，本版不增加Kelivo兼容补丁；不将这一结论扩展为Silvermoon计费已验证。
