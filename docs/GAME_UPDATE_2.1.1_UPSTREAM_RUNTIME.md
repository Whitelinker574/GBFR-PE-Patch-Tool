# 游戏 2.1.1：上游实时功能证据核对

核对日期：2026-12-06（北京时间）。[Cygames 2.1.1 公告](https://relink-ragnarok.granbluefantasy.com/chs/updates/433/)确认游戏版本。BitterG 已于 12 月 3 日正式发布 [v1.11.0](https://github.com/BitterG/GBFR-PE-Patch-Tool/releases/tag/v1.11.0)，标签指向 `a62964e`。发行说明明确提到更高的召唤石属性和更新造成的功能失效修复；具体范围下钻到 [v1.10.4 → v1.11.0](https://api.github.com/repos/BitterG/GBFR-PE-Patch-Tool/compare/v1.10.4...v1.11.0) 的提交，而不把简短的发布说明当成逐项实机验收单。

| 功能 | 上游 2.1.1 发布证据 | 本项目核对结果 |
| --- | --- | --- |
| 怪物增强 | [2.1.1 适配提交](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/cd135c7b9154ff2d5797899fd699b70a81b9a423)；[极星血量](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/15e7df1f20a7e8d1742b67ea21f668b15c470c33)与[极星 OD](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/a08466098997338be14aa9e16af1b694b0290163)是游戏更新前已有的扩展 | 本项目有对应怪物工具，旧版本的测试不构成 2.1.1 实机证据 |
| 连续挑战（超过 10 次） | [单独修复提交](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/5194d2be77cc955d81192af305bbd915c78cf20a)并新增回归测试 | 本地已有旧版连续挑战回归，没有随 v2.0.29 开放 2.1.1 |
| 自动喇叭 | [单独适配提交](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/ea5cb52b3fc7ee30e4546e4a686bf0b3f27a525b) | 不等同于本项目的队友配装检测或房间生命周期 |
| 角色上限突破 | [单独适配提交](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/a92387f9f511652fb7ce6dbf8582483ff31320ef)并新增回归测试 | 离线存档的字段回读不是实时面板的回归 |
| 新版召唤石 | [加入新类型及第三档附加词条](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/955f50f0978c05f6aeec7046b6dee7607faed788)；[后续把主加护等级上限修正为 15、新附加档位用原始索引 0–2](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/3ac76f68398732fe470a3ea015de3b787ce072ef) | 本地未发布改动已有官方表部署、存档预览与限定的独立副本导出；已文件回读，尚无游戏载入和实时编辑验收。参见[本地实证记录](GAME_UPDATE_2.1.1_RESEARCH.md) |
| 金币、MSP 与 CP | [PR #45](https://github.com/BitterG/GBFR-PE-Patch-Tool/pull/45)区分未加载与显式零，使用模拟数据验证部分读取、写后回读及输入边界；并入 v1.11.0 | 已在 [e629be9](https://github.com/Whitelinker574/GBFR-PE-Patch-Tool/commit/e629be90aae38b446f2e89f91c1248dcb6d43a93)借鉴部分读取语义；该修复不改变 2.1.1 实时连接范围 |

[标签到上游 master](https://api.github.com/repos/BitterG/GBFR-PE-Patch-Tool/compare/v1.11.0...3e25b45b84fbed8bf0644a256316f07e3a380e7b)另有两条提交，涉及中英文 README 与工具版本号；没有额外的实时功能改动。本项目公开最新仍是 [v2.0.29](https://github.com/Whitelinker574/GBFR-PE-Patch-Tool/releases/tag/v2.0.29)，其中新版本游戏的支持仅为因子及祝福石离线炼成，不包含实时连接。

上游标签对照没有提供本项目镜头、音频、虚拟因子、空间移动或队友配装检测的 2.1.1 实机证据。上游修复列表用于确定验收优先级，不能替代本项目逐功能的行为检查、写后回读及停用恢复验收。此核对未运行上游安装包、未改本机游戏进程、未发布版本。

本项目后续单独取得的[2.1.1 PE 正对照与实机面板证据](GAME_UPDATE_2.1.1_RESEARCH.md#211-pe-正对照与本机角色面板)适用于本地只读队伍数据和当前角色属性面板，不改变本表中各项实时写入的验收状态。
