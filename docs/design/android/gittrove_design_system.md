---
name: "GitTrove Android Design System"
description: "Modern, restrained native Android Material Design 3 system for GitTrove, an open-source GitHub Android app store in Cobalt Blue."
---

## Overview

GitTrove 是一款免费、开源、专注于 GitHub 开源 Android 应用的应用商店。界面设计以「现代、精致、克制」为核心原则，结合 Material Design 3 原生交互规范与清晰的信息层级，帮助普通 Android 用户与开源爱好者轻松发现、下载并安装优质开源软件。

- **品牌气质**：可信赖的开源社区品质感，延续 GitTrove 桌面端的钴蓝色（Cobalt Blue）主色调。
- **视觉克制**：依赖柔和的色调层级（Tonal Layers）、轻量分隔线与适度留白建立结构，**严禁**大面积渐变、玻璃拟态（backdrop-blur）、厚重投影或装饰性元素，避免桌面软件缩小版或后台管理面板的视觉感。
- **双主题支持**：同时提供纯净浅色模式与深邃中性灰深色模式（严禁纯黑 `#000000` 背景），确保文本与图标在两种模式下均达到 WCAG AA 对比度标准。

## Colors

以钴蓝色（`#1E56D9`）作为品牌锚点，派生出符合 Material Design 3 对比度规范的浅色与深色语义色板。状态色（成功、警告、错误）仅用于下载进度、校验结果与权限提示，绝不用于装饰。

```yaml
colors:
  brand-cobalt: "#1E56D9"
  success: "#146C2E"
  on-success: "#FFFFFF"
  success-container: "#C4EED0"
  on-success-container: "#072711"
  warning: "#8C5000"
  on-warning: "#FFFFFF"
  warning-container: "#FFDCBE"
  on-warning-container: "#2C1600"
  light:
    primary: "#164ECA"
    on-primary: "#FFFFFF"
    primary-container: "#1E56D9"
    on-primary-container: "#FFFFFF"
    primary-tint: "#EBF1FF"
    on-primary-tint: "#0A328F"
    secondary: "#475569"
    on-secondary: "#FFFFFF"
    secondary-container: "#EDF1F7"
    on-secondary-container: "#1E293B"
    tertiary: "#842B00"
    on-tertiary: "#FFFFFF"
    tertiary-container: "#FFDBCE"
    on-tertiary-container: "#380D00"
    error: "#BA1A1A"
    on-error: "#FFFFFF"
    error-container: "#FFDAD6"
    on-error-container: "#410002"
    background: "#FFFFFF"
    on-background: "#111827"
    surface: "#FFFFFF"
    surface-dim: "#E5E7EB"
    surface-bright: "#FFFFFF"
    surface-container-lowest: "#FFFFFF"
    surface-container-low: "#F6F7FA"
    surface-container: "#F0F2F6"
    surface-container-high: "#E8EBF2"
    surface-container-highest: "#DFE3EC"
    on-surface: "#111827"
    surface-variant: "#E5E7EB"
    on-surface-variant: "#4B5563"
    outline: "#6B7280"
    outline-variant: "#E5E7EB"
    inverse-surface: "#1F2937"
    inverse-on-surface: "#F9FAFB"
    inverse-primary: "#93B4FF"
  dark:
    primary: "#93B4FF"
    on-primary: "#00297B"
    primary-container: "#1E56D9"
    on-primary-container: "#FFFFFF"
    primary-tint: "#1A2947"
    on-primary-tint: "#D6E2FF"
    secondary: "#94A3B8"
    on-secondary: "#0F172A"
    secondary-container: "#1E2532"
    on-secondary-container: "#E2E8F0"
    tertiary: "#FFB59A"
    on-tertiary: "#5B1B00"
    tertiary-container: "#802A00"
    on-tertiary-container: "#FFDBCE"
    error: "#FFB4AB"
    on-error: "#690005"
    error-container: "#93000A"
    on-error-container: "#FFDAD6"
    background: "#111318"
    on-background: "#F3F4F6"
    surface: "#111318"
    surface-dim: "#111318"
    surface-bright: "#2D323E"
    surface-container-lowest: "#0B0D11"
    surface-container-low: "#181B22"
    surface-container: "#1E222B"
    surface-container-high: "#262B36"
    surface-container-highest: "#303644"
    on-surface: "#F3F4F6"
    surface-variant: "#2B303C"
    on-surface-variant: "#9CA3AF"
    outline: "#6B7280"
    outline-variant: "#2B303C"
    inverse-surface: "#F3F4F6"
    inverse-on-surface: "#111827"
    inverse-primary: "#164ECA"
```

## Typography

采用 **Noto Sans SC** 作为全应用简体中文与 UI 主字体，保证中文字符与数字在移动端小字号下的清晰度；技术信息（如 APK 文件名、版本号、SHA-256 校验值、文件大小）使用等宽字体 **Spline Sans Mono**，并配合 `tabular-nums` 实现列表数值对齐。

```yaml
typography:
  display-sm:
    fontFamily: "Noto Sans SC"
    fontSize: 28px
    fontWeight: 700
    lineHeight: 36px
    letterSpacing: -0.25px
  headline-md:
    fontFamily: "Noto Sans SC"
    fontSize: 22px
    fontWeight: 700
    lineHeight: 28px
    letterSpacing: 0px
  headline-sm:
    fontFamily: "Noto Sans SC"
    fontSize: 20px
    fontWeight: 600
    lineHeight: 26px
    letterSpacing: 0px
  title-lg:
    fontFamily: "Noto Sans SC"
    fontSize: 18px
    fontWeight: 600
    lineHeight: 24px
    letterSpacing: 0px
  title-md:
    fontFamily: "Noto Sans SC"
    fontSize: 16px
    fontWeight: 600
    lineHeight: 22px
    letterSpacing: 0px
  title-sm:
    fontFamily: "Noto Sans SC"
    fontSize: 14px
    fontWeight: 600
    lineHeight: 20px
    letterSpacing: 0.1px
  body-lg:
    fontFamily: "Noto Sans SC"
    fontSize: 15px
    fontWeight: 400
    lineHeight: 22px
    letterSpacing: 0px
  body-md:
    fontFamily: "Noto Sans SC"
    fontSize: 14px
    fontWeight: 400
    lineHeight: 20px
    letterSpacing: 0.1px
  body-sm:
    fontFamily: "Noto Sans SC"
    fontSize: 12px
    fontWeight: 400
    lineHeight: 16px
    letterSpacing: 0.2px
  label-lg:
    fontFamily: "Noto Sans SC"
    fontSize: 14px
    fontWeight: 500
    lineHeight: 20px
    letterSpacing: 0.1px
  label-md:
    fontFamily: "Noto Sans SC"
    fontSize: 12px
    fontWeight: 500
    lineHeight: 16px
    letterSpacing: 0.2px
  label-sm:
    fontFamily: "Noto Sans SC"
    fontSize: 12px
    fontWeight: 500
    lineHeight: 14px
    letterSpacing: 0.3px
  mono-sm:
    fontFamily: "Spline Sans Mono"
    fontSize: 12px
    fontWeight: 400
    lineHeight: 16px
    letterSpacing: 0px
  mono-xs:
    fontFamily: "Spline Sans Mono"
    fontSize: 12px
    fontWeight: 400
    lineHeight: 14px
    letterSpacing: 0px
```

## Layout & Spacing

以 **393 × 852 dp** 手机竖屏为基准视口，遵循 4px/8px 网格体系：
- **安全区域**：顶部预留 Android 状态栏（时间、信号、电量，高度 `28px`）；底部预留手势导航条区域（`24px`），底部固定导航栏总高度为 `80px`（含手势条安全区）。
- **页面边距**：左右统一 `16px`（`page-margin`），确保紧凑但不拥挤。
- **列表与网格**：应用列表采用 `12px` 垂直间距或双列网格（`12px` 间距）；区块之间使用 `24px` 垂直间距。

```yaml
spacing:
  xs: 4px
  sm: 8px
  md: 12px
  lg: 16px
  xl: 20px
  2xl: 24px
  3xl: 32px
  page-margin: 16px
```

## Elevation & Depth

采用 Material Design 3 **色调层级（Tonal Elevation）** 与 **1px 轻量分隔线（`outline-variant`）** 区分界面层次：
- 页面底色使用 `surface`，普通列表项直接置于 `surface` 上，通过 `outline-variant` 轻量分隔线或留白区分。
- 精选卡片、搜索框与底部导航栏使用 `surface-container-low` 或 `surface-container`，仅底部弹出面板（Modal Bottom Sheet）与悬浮固定操作栏使用极轻的 1px 描边与微弱环境阴影，绝不使用厚重投影或毛玻璃模糊。

## Shapes

统一的圆角体系使应用图标、卡片、按钮与底部面板保持一致的亲和力：

```yaml
rounded:
  xs: 4px
  sm: 8px
  md: 12px
  lg: 16px
  xl: 24px
  full: 9999px
```

- **应用图标**：`16px`（`rounded-lg`）圆角矩形，搭配 1px 极淡内描边防白边融底。
- **主按钮 / 胶囊筛选标签**：`9999px`（`rounded-full`）胶囊形或 `12px`（`rounded-md`）圆角。
- **卡片与搜索框**：`16px`（`rounded-lg`）或 `9999px`（搜索栏胶囊）。
- **底部弹出面板**：顶部左右 `24px`（`rounded-t-xl`）。

## Motion & Micro-interaction

动效克制、迅速，仅在状态切换与 GitHub 联网搜索时提供明确反馈：
- **状态切换**：按钮按下、标签切换在 `150ms` 内完成。
- **星轨搜索动画**：联网搜索 GitHub 时，在中心品牌图标外围展示细线双轨行星旋转动画（仅改变 `transform: rotate`，不触发布局重排），表达「正在探索 GitHub 开源星海」的意象。

```yaml
motion:
  state-change:
    duration: 150ms
    delay: 0ms
    timingFunction: ease-out
  sheet-enter:
    duration: 260ms
    delay: 0ms
    timingFunction: cubic-bezier(0.2, 0, 0, 1)
  orbit-spin:
    duration: 2400ms
    delay: 0ms
    timingFunction: linear
```

## Voice & Content Strategy

- **语言**：全界面使用自然、地道、简练的**简体中文**。
- **术语统一**：使用「下载」「继续下载」「暂停」「安装」「下载新版」「查看进度」「适合当前设备」，严禁把「已下载 APK」误标为「已安装」。
- **真实克制**：不虚构评分、评论数、下载排行榜或商业促销标签；仅展示 GitHub 真实存在的信息（应用名称、仓库所有者、Star 数量、开源协议、版本与架构）。

## Components

Component implementations live as individual HTML sticker sheet files in
`components/`. Each file contains the canonical, styled HTML components with
`<!-- COMPONENT: name -->` comment markers. Read each file before use.

- **Button** → `@components/button.html` — `button-primary`, `button-icon`, `button-with-icon`
- **Card** → `@components/card.html` — `card-elevated`, `card-action`, `card-interactive`, `card-interactive-2`
- **Chip** → `@components/chip.html` — `chip-action`, `chip-input`, `chip-with-icon`
- **List** → `@components/list.html` — `list-single`, `list-two-line`, `list-leading-icon`, `list-trailing-action`, `list-interactive`, `list-interactive-2`
- **Searchbar** → `@components/searchbar.html` — `searchbar-standard`, `searchbar-with-suggestions`
