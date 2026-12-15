---
name: "Cobalt Mist Glass"
description: "Luminous frosted-glass desktop utility design system for GitHub network acceleration and release management."
---

> **项目适配版 2026-12-12**。本文件保留 Stitch 的视觉变量，已按[页面原稿](README.md)修正导航、标签和面板规则。具体页面以对应 PNG 为准，深色映射、字体替代和窗口缩放见 [MyGo 规范](../2026-12-13-ui-design.md#tokens)。

## Overview

**Cobalt Mist Glass** is a light and dark frosted glassmorphism design system crafted for a desktop GitHub network acceleration and Release download utility. It replaces flat, lifeless utility chrome with layered translucent surfaces, crisp specular highlights, and cool atmospheric depth.

- **Audience:** Software engineers and open-source users on desktop who want instant clarity on connection health, latency metrics, proxy routing, and Release downloads without visual clutter.
- **Style:** **Glassmorphism (拟态玻璃)** inspired by modern desktop translucent materials—frosted white glass panels (`backdrop-blur-xl`, translucent white fills, subtle 0.5 DIP edges, and soft ambient shadows) floating over a serene, cool-mist atmospheric canvas.
- **Personality:** Calm, crisp, technical, and trustworthy.

## Colors

The palette anchors on a deep **Cobalt Blue** primary (`#004BC3` / `#1D63ED`) for active states, primary actions, and brand presence, paired with cool slate-tinted neutrals and semantic status hues reserved strictly for network health and engine state.

- **Primary:** Use cobalt for branding, toggles and primary actions. The selected page uses an inverse surface and contrasting text.
- **Surface & Glass Layers:** Cool pearl-tinted whites and soft lavender-slate tints (`#FAF8FF` to `#E1E2ED`) used at controlled translucencies in glassmorphic cards and settings panels.
- **Status Colors:** Emerald green for active engine / healthy latency, amber for degraded / unverified states, and crimson for connection failures.

```yaml
colors:
  success: "#0F7B4D"
  on-success: "#FFFFFF"
  success-container: "#D8F5E5"
  on-success-container: "#074F30"
  warning: "#A15C07"
  on-warning: "#FFFFFF"
  warning-container: "#FDECC8"
  on-warning-container: "#693B02"
  light:
    primary: "#004BC3"
    on-primary: "#FFFFFF"
    primary-container: "#1D63ED"
    on-primary-container: "#EEEFFF"
    secondary: "#485C96"
    on-secondary: "#FFFFFF"
    secondary-container: "#A8BCFD"
    on-secondary-container: "#364A83"
    tertiary: "#973500"
    on-tertiary: "#FFFFFF"
    tertiary-container: "#BF4500"
    on-tertiary-container: "#FFEDE7"
    error: "#BA1A1A"
    on-error: "#FFFFFF"
    error-container: "#FFDAD6"
    on-error-container: "#93000A"
    background: "#FAF8FF"
    on-background: "#191B23"
    surface: "#FAF8FF"
    surface-dim: "#D9D9E5"
    surface-bright: "#FAF8FF"
    surface-container-lowest: "#FFFFFF"
    surface-container-low: "#F2F3FF"
    surface-container: "#EDEDF9"
    surface-container-high: "#E7E7F3"
    surface-container-highest: "#E1E2ED"
    on-surface: "#191B23"
    surface-variant: "#DFE2F4"
    on-surface-variant: "#424655"
    outline: "#737686"
    outline-variant: "#C3C6D7"
    inverse-surface: "#2E3039"
    inverse-on-surface: "#EFF0FC"
    inverse-primary: "#B3C5FF"
  dark:
    primary: "#B3C5FF"
    on-primary: "#002A76"
    primary-container: "#1D63ED"
    on-primary-container: "#EEEFFF"
    secondary: "#B3C5FF"
    on-secondary: "#162D65"
    secondary-container: "#2F447D"
    on-secondary-container: "#9FB3F3"
    tertiary: "#FFB599"
    on-tertiary: "#5A1C00"
    tertiary-container: "#BF4500"
    on-tertiary-container: "#FFEDE7"
    error: "#FFB4AB"
    on-error: "#690005"
    error-container: "#93000A"
    on-error-container: "#FFDAD6"
    background: "#11131B"
    on-background: "#E1E2ED"
    surface: "#11131B"
    surface-dim: "#11131B"
    surface-bright: "#373942"
    surface-container-lowest: "#0C0E16"
    surface-container-low: "#191B23"
    surface-container: "#1D1F28"
    surface-container-high: "#272A32"
    surface-container-highest: "#32343D"
    on-surface: "#E1E2ED"
    surface-variant: "#424655"
    on-surface-variant: "#C3C6D7"
    outline: "#8D90A1"
    outline-variant: "#424655"
    inverse-surface: "#E1E2ED"
    inverse-on-surface: "#2E3039"
    inverse-primary: "#0054D8"
```

## Typography

A three-role technical pairing combining **Alata** for clean geometric headings, **Instrument Sans** for crisp UI labels and Chinese/English mixed body text, and **Red Hat Mono** for domains, IP addresses, timestamps, and latency figures (`tabular-nums`).

```yaml
typography:
  display-lg:
    fontFamily: "Alata"
    fontSize: 36px
    fontWeight: 600
    lineHeight: 44px
    letterSpacing: -0.5px
  display-lg-mobile:
    fontFamily: "Alata"
    fontSize: 28px
    fontWeight: 600
    lineHeight: 34px
    letterSpacing: -0.25px
  headline-lg:
    fontFamily: "Alata"
    fontSize: 24px
    fontWeight: 600
    lineHeight: 32px
    letterSpacing: -0.25px
  headline-md:
    fontFamily: "Alata"
    fontSize: 18px
    fontWeight: 600
    lineHeight: 26px
    letterSpacing: -0.15px
  title-md:
    fontFamily: "Instrument Sans"
    fontSize: 15px
    fontWeight: 600
    lineHeight: 22px
    letterSpacing: 0px
  body-md:
    fontFamily: "Instrument Sans"
    fontSize: 14px
    fontWeight: 400
    lineHeight: 20px
    letterSpacing: 0px
  body-sm:
    fontFamily: "Instrument Sans"
    fontSize: 12px
    fontWeight: 400
    lineHeight: 18px
    letterSpacing: 0px
  label-lg:
    fontFamily: "Instrument Sans"
    fontSize: 14px
    fontWeight: 500
    lineHeight: 20px
    letterSpacing: 0px
  label-sm:
    fontFamily: "Instrument Sans"
    fontSize: 12px
    fontWeight: 500
    lineHeight: 16px
    letterSpacing: 0.3px
  mono-md:
    fontFamily: "Red Hat Mono"
    fontSize: 13px
    fontWeight: 500
    lineHeight: 18px
    letterSpacing: 0px
  mono-lg:
    fontFamily: "Red Hat Mono"
    fontSize: 22px
    fontWeight: 600
    lineHeight: 28px
    letterSpacing: -0.25px
```

## Layout & Spacing

Center a six-item navigation pill in the platform title bar. Use a centered workspace up to 1280 DIP wide. The overview uses a 5/4/3 grid followed by an 8/4 row. Only settings use a left category list.

```yaml
spacing:
  gutter-xs: 4px
  gutter-sm: 8px
  gutter-md: 16px
  gutter-lg: 24px
  gutter-xl: 32px
  section: 40px
  page-margin: 24px
```

## Elevation & Depth

Depth is achieved through **Glassmorphism (frosted translucent layering)** rather than heavy drop shadows or opaque flat boxes:

- **Backdrop Canvas:** A soft, cool-mist atmospheric gradient field (`light-surface` to `light-surface-container`) with gentle radial light washes so frosted panels visibly refract color and depth behind them.
- **Primary glass cards** use white at about 90% opacity in light mode and `#1A1F2C` at about 92% in dark mode, with a subtle 0.5 DIP edge and a soft shadow.
- **Recessed surfaces** use a cooler background for rows, version comparisons and settings groups.
- **Interactive Hover Lift:** Interactive rows and cards brighten their glass fill (`hover:bg-light-surface-container-lowest/90`) without heavy border jumps.

## Shapes

Use `xl` (20 DIP) for outer cards, `lg` or `md` (16 or 12 DIP) for nested surfaces, and half the component height for pills.

```yaml
rounded:
  sm: 6px
  DEFAULT: 10px
  md: 12px
  lg: 16px
  xl: 20px
  full: 9999px
```

## Motion & Micro-interaction

Motion is crisp, fluid, and restrained—matching desktop utility responsiveness.

```yaml
motion:
  state-change:
    duration: 150ms
    delay: 0ms
    timingFunction: cubic-bezier(0.2, 0, 0, 1)
  surface-enter:
    duration: 240ms
    delay: 0ms
    timingFunction: cubic-bezier(0.2, 0, 0, 1)
  surface-exit:
    duration: 160ms
    delay: 0ms
    timingFunction: cubic-bezier(0.4, 0, 1, 1)
```

## Voice & Content Strategy

- **Navigation** follows this order in Chinese. 连接概览 → 版本查询 → 下载任务 → 我的应用 → 网络诊断 → 应用设置。
- **Numbers & Technical Strings:** All latencies (`24 ms`), percentages (`99.4%`), IPv4 addresses (`57.155.223.240`), and domain names (`github.com`, `api.github.com`) use `Red Hat Mono` with `tabular-nums`.
- **Action Labels:** Concise verb phrases (`全部检测`, `立即更新`, `检测连接`).

## Components

Refer to the [paired page sources](README.md) for individual controls and their context. Implement them with shared MyGo components and check the rendered result against the matching PNG.
