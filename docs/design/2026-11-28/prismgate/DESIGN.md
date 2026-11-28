---
name: PrismGate 棱镜网关管理后台
colors:
  surface: '#f8f9ff'
  surface-dim: '#cbdbf5'
  surface-bright: '#f8f9ff'
  surface-container-lowest: '#ffffff'
  surface-container-low: '#eff4ff'
  surface-container: '#e5eeff'
  surface-container-high: '#dce9ff'
  surface-container-highest: '#d3e4fe'
  on-surface: '#0b1c30'
  on-surface-variant: '#3f4944'
  inverse-surface: '#213145'
  inverse-on-surface: '#eaf1ff'
  outline: '#6f7974'
  outline-variant: '#bec9c2'
  surface-tint: '#126b52'
  primary: '#00523d'
  on-primary: '#ffffff'
  primary-container: '#146c53'
  on-primary-container: '#9aeaca'
  inverse-primary: '#87d6b7'
  secondary: '#904d00'
  on-secondary: '#ffffff'
  secondary-container: '#fe932c'
  on-secondary-container: '#663500'
  tertiary: '#95000c'
  on-tertiary: '#ffffff'
  tertiary-container: '#c00815'
  on-tertiary-container: '#ffcfc9'
  error: '#ba1a1a'
  on-error: '#ffffff'
  error-container: '#ffdad6'
  on-error-container: '#93000a'
  primary-fixed: '#a3f3d3'
  primary-fixed-dim: '#87d6b7'
  on-primary-fixed: '#002117'
  on-primary-fixed-variant: '#00513d'
  secondary-fixed: '#ffdcc3'
  secondary-fixed-dim: '#ffb77d'
  on-secondary-fixed: '#2f1500'
  on-secondary-fixed-variant: '#6e3900'
  tertiary-fixed: '#ffdad6'
  tertiary-fixed-dim: '#ffb4ab'
  on-tertiary-fixed: '#410002'
  on-tertiary-fixed-variant: '#93000b'
  background: '#f8f9ff'
  on-background: '#0b1c30'
  surface-variant: '#d3e4fe'
typography:
  headline-lg:
    fontFamily: Inter
    fontSize: 24px
    fontWeight: '600'
    lineHeight: 32px
    letterSpacing: -0.02em
  headline-lg-mobile:
    fontFamily: Inter
    fontSize: 20px
    fontWeight: '600'
    lineHeight: 28px
    letterSpacing: -0.01em
  headline-md:
    fontFamily: Inter
    fontSize: 18px
    fontWeight: '600'
    lineHeight: 26px
    letterSpacing: -0.01em
  headline-sm:
    fontFamily: Inter
    fontSize: 15px
    fontWeight: '600'
    lineHeight: 22px
  body-md:
    fontFamily: Inter
    fontSize: 13px
    fontWeight: '400'
    lineHeight: 20px
  body-sm:
    fontFamily: Inter
    fontSize: 12px
    fontWeight: '400'
    lineHeight: 18px
  label-lg:
    fontFamily: Inter
    fontSize: 13px
    fontWeight: '500'
    lineHeight: 18px
  label-md:
    fontFamily: Inter
    fontSize: 12px
    fontWeight: '500'
    lineHeight: 16px
  label-sm:
    fontFamily: Inter
    fontSize: 11px
    fontWeight: '500'
    lineHeight: 14px
    letterSpacing: 0.02em
  mono-sm:
    fontFamily: JetBrains Mono
    fontSize: 12px
    fontWeight: '400'
    lineHeight: 18px
rounded:
  sm: 0.125rem
  DEFAULT: 0.25rem
  md: 0.375rem
  lg: 0.5rem
  xl: 0.75rem
  full: 9999px
spacing:
  gutter: 1rem
  margin: 1.5rem
  space-xs: 0.25rem
  space-sm: 0.5rem
  space-md: 0.75rem
  space-lg: 1rem
  space-xl: 1.5rem
---

## 品牌与风格

本设计系统面向 **PrismGate（棱镜网关）** 模型网关管理后台，服务于需要高频监控 API 渠道、管理 Key 池、配置模型路由与核对账单费用的运维工程师与技术团队。

整体采用**现代企业级极简主义（Corporate / Modern Minimalism）**风格，强调**高信息密度、低视觉干扰与精准的语义反馈**。界面以大面积中性浅灰为画布，将纯白数据容器与深青绿/翡翠绿主操作色清晰区隔，确保用户在长时间进行多维度数据对比、状态排查与批量操作时保持专注与高效。

## 色彩系统

本设计系统采用浅色（Light）默认模式，色彩体系围绕**高对比度文本、低饱和度背景与高辨识度语义状态**构建：

- **主品牌色（Primary - 深青绿 `#146C53`）**：用于核心操作按钮（如“+ 新增渠道”）、侧边栏激活态文字与图标、以及关键链接。搭配极浅薄荷绿（`#ECFDF5`）作为激活态背景或“渠道开启/正常”状态标签底色。
- **辅助/警告色（Secondary - 琥珀色 `#D97706`）**：用于“草稿待发布”提示横幅、待生效状态标识及需要用户注意的非阻塞性告警，搭配浅暖黄底色（`#FFFBEB`）与浅琥珀边框（`#FDE68A`）。
- **异常/危险色（Tertiary - 警示红 `#DC2626`）**：用于欠费警告、渠道异常断开、高危删除操作及错误提示，确保故障信息在密集表格中第一时间被捕获。
- **中性色（Neutral - `#64748B` 为基准）**：
  - 页面主画布采用极浅冷灰（`#F7F8FA`），表格与卡片采用纯白（`#FFFFFF`），通过明度差自然划分区域。
  - 主文本采用深石板灰（`#111827`），次要说明与表头采用中灰（`#6B7280`），分割线与边框采用浅灰（`#E5E7EB`）。

## 字体与排版

为满足桌面端管理后台高密度数据展示与快速扫描的需求，本设计系统选用 **Inter** 作为核心无衬线字体（中文环境回退至系统默认无衬线体如 PingFang SC / Microsoft YaHei），并在 IP 地址、URL、API Key 及状态码等技术字段中结合 **JetBrains Mono** 等宽字体。

- **紧凑型字号阶梯**：正文字号锁定在 `13px`（`body-md`），辅助信息与表头使用 `12px`（`body-sm` / `label-md`），在保证清晰可读的前提下最大化单屏可容纳的数据行数。
- **数字与对齐**：表格中的数值（如 Key 数量、模型数、费用余额）应启用 `tabular-nums` 等宽数字特性，确保纵向数据对比时小数点与位数严格对齐。
- **响应式适配**：桌面端页面主标题为 `24px`，在窄屏或平板端自动缩放至 `20px`（`headline-lg-mobile`），避免标题换行占用过多垂直空间。

## 布局与间距

本设计系统采用**流式栅格（Fluid Grid）**结合固定侧边栏的经典后台布局，专为 `1280px` 及以上桌面端宽屏优化：

- **整体框架**：左侧固定宽度导航栏（`220px`），右侧为主内容区。主内容区顶部为固定面包屑导航栏，下方为流式工作区，外边距（`margin`）为 `1.5rem`（`24px`），栅格列间距（`gutter`）为 `1rem`（`16px`）。
- **紧凑间距节奏**：组件内部采用 `4px`（`0.25rem`）为基准的紧凑型间距阶梯。表格单元格内边距、表单控件间距以及操作栏元素间隔优先使用 `space-sm`（`8px`）与 `space-md`（`12px`），确保工具栏、提示条与数据表格之间结构紧凑、无多余留白。
- **响应式断点**：
  - **桌面端（`>= 1280px`）**：标准双栏布局，表格完整展示所有数据列。
  - **平板端（`768px - 1279px`）**：左侧边栏可折叠为图标模式或抽屉菜单，表格支持水平滚动并固定首列（渠道名称）与末列（操作）。

## 层级与深度

本设计系统采用**低对比度轮廓线（Low-Contrast Outlines）与 tonal 明度分层**来构建清晰、克制的视觉层级，避免厚重阴影带来的视觉噪点：

- **表面分层**：以浅灰画布（`#F7F8FA`）为底层，纯白（`#FFFFFF`）作为表格、卡片及侧边栏的承载面，通过明度对比自然确立前景与背景关系。
- **幽灵边框（Ghost Borders）**：所有纯白卡片、数据表格容器、输入框及次要按钮均使用 `1px solid #E5E7EB` 的低对比度细边框进行边界界定，保持界面利落、扁平。
- **浮层与弹窗**：仅在下拉菜单、模态框（Modal）或悬浮提示（Tooltip）等临时交互层中使用极柔和的环境阴影（如 `0 4px 12px rgba(17, 24, 39, 0.08)`），以明确其脱离文档流的浮层属性。

## 形态与圆角

本设计系统采用**克制的微圆角（Soft - `0.25rem` / `4px` 至 `6px`）**形态语言，兼顾现代感与专业工具的严谨性：

- 按钮、输入框、状态标签（Badge）及提示横幅采用 `4px - 6px` 圆角，边缘利落，适合密集排列。
- 较大面积的纯白数据表格容器与卡片使用 `8px`（`rounded-lg`）圆角，柔化大块面的生硬感。
- 全系统避免使用大圆角或全胶囊形（Pill）主按钮，以维持紧凑、高效的工程化视觉特征。

## 核心组件规范

- **按钮（Buttons）**：
  - **主操作按钮**：深青绿填充（`#146C53`），纯白文字，高度 `32px - 36px`，用于“+ 新增渠道”等核心动作。
  - **次要/刷新按钮**：纯白底色配 `1px` 浅灰边框（`#E5E7EB`），深灰文字，用于“刷新”、“上一页/下一页”。
  - **表格内联操作**：采用无边框文字链或极简图标+文字（如“配置”、“关闭”、“模型发现”），默认深青绿或中性灰，悬停时高亮，减少表格视觉负担。
- **状态标签（Chips / Badges）**：
  - 采用紧凑型矩形微圆角标签，内边距 `2px 8px`，`12px` 字号。
  - **正常/开启**：浅绿底（`#ECFDF5`）+ 深绿字（`#047857`）。
  - **草稿/待发布**：浅琥珀底（`#FFFBEB`）+ 琥珀字（`#B45309`）。
  - **欠费/异常**：浅红底（`#FEF2F2`）+ 深红字（`#B91C1C`）。
- **数据表格（Tables）**：
  - 纯白容器配 `1px` 外边框，表头使用极浅灰底或纯白底配 `12px` 中灰文字（`#6B7280`）。
  - 行高控制在 `48px - 56px`（支持单行或主副双行信息，如渠道名称+URL），行间以 `1px solid #F3F4F6` 分隔，悬停时行背景变为 `#F9FAFB`。
  - 支持行首复选框以进行高频批量操作（如批量启停、批量发布草稿）。
- **输入框与搜索栏（Input Fields）**：
  - 高度 `34px - 36px`，纯白底色，`1px` 浅灰边框，聚焦时边框变为深青绿（`#146C53`）并伴随极浅的绿色外发光环。
- **提示横幅（Alert Banners）**：
  - 用于展示全局业务规则或草稿状态提醒，采用浅暖黄底色与 `1px` 浅琥珀边框，内边距紧凑（`10px 16px`），确保信息传达清晰且不挤占首屏表格空间。
- **复选框与单选框（Checkboxes & Radios）**：
  - 尺寸为 `16px x 16px`，未选中时为 `1px` 浅灰边框，选中态使用深青绿（`#146C53`）填充并搭配白色勾选图标。