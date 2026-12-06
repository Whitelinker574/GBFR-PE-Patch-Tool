# 游戏 2.1.1：上游实时功能证据核对

核对日期：2026-12-06（北京时间）。[Cygames 2.1.1 公告](https://relink-ragnarok.granbluefantasy.com/chs/updates/433/)确认游戏版本。BitterG 已于 12 月 3 日正式发布 [v1.11.0](https://github.com/BitterG/GBFR-PE-Patch-Tool/releases/tag/v1.11.0)，标签指向 `a62964e`。发行说明明确提到更高的召唤石属性和更新造成的功能失效修复；具体范围下钻到 [v1.10.4 → v1.11.0](https://api.github.com/repos/BitterG/GBFR-PE-Patch-Tool/compare/v1.10.4...v1.11.0) 的提交，而不把简短的发布说明当成逐项实机验收单。

| 功能 | 上游 v1.11.0 实际改动与测试范围 | 本项目 2.1.1 证据边界 |
| --- | --- | --- |
| 怪物增强 | [cd135c7b](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/cd135c7b9154ff2d5797899fd699b70a81b9a423) 涉及生命（含备用路径）、怪物伤害、单人防御倍率、昏厥条、Overdrive 状态和 OD 条变化率，也调整了关闭 OD 变化率时的恢复处理；该提交未增改测试文件。[极星血量](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/15e7df1f20a7e8d1742b67ea21f668b15c470c33)和[极星 OD](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/a08466098997338be14aa9e16af1b694b0290163)是此前两次功能扩展。 | 未用本项目实测 2.1.1 战斗中的倍率、状态变化或停用恢复。 |
| 背包物品数量设为 45 | 这一辅助项也在 [cd135c7b](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/cd135c7b9154ff2d5797899fd699b70a81b9a423) 的更新清单内；不是怪物战斗效果，也不能据此推断整个背包编辑器均已适配。 | 未用本项目实测此项写入。 |
| 连续挑战（超过 10 次） | [5194d2be](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/5194d2be77cc955d81192af305bbd915c78cf20a) 修复原有限制开关。根程序与内部后端均加入样本测试，区分默认和已启用状态，接受样本中的位置变化，并排除相似但无关的情况。 | 样本测试没有进行第 11 次任务。本项目的旧版回归也不构成 2.1.1 越过第十次或停用后恢复限制的实测。 |
| 自动喇叭 | [ea5cb52b](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/ea5cb52b3fc7ee30e4546e4a686bf0b3f27a525b) 更新既有游戏内聊天发送功能；未改前端、未增改测试文件。[该标签的页面](https://github.com/BitterG/GBFR-PE-Patch-Tool/blob/v1.11.0/frontend/src/components/AutoChat.vue)原已区分立即发送和按间隔发送。 | 未用本项目实测消息送达、定时发送或停止；此项也不是队友配装检测或房间生命周期的证据。 |
| 角色上限突破 | [a92387f9](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/a92387f9f511652fb7ce6dbf8582483ff31320ef) 适配当前所选角色的上限突破属性（[功能说明](https://github.com/BitterG/GBFR-PE-Patch-Tool/blob/v1.11.0/README.md)），不是提高角色等级上限。新增样本测试区分默认与已启用状态，拒绝尾部损坏样本。 | 测试未切换游戏角色、修改属性或保存。离线字段回读、我方只读角色面板都不证明这个实时编辑器能写入或恢复。 |
| Windows 构建 | [a92387f9](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/a92387f9f511652fb7ce6dbf8582483ff31320ef) 同时修改构建脚本：缺少 Go 依赖校验文件时补齐、前端产物为空时为绑定生成准备占位页，并调整最终 Wails 构建选项。 | 这是打包修复，不是新的游戏功能或运行时测试。 |
| 新版召唤石 | [加入新类型及第三档附加词条](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/955f50f0978c05f6aeec7046b6dee7607faed788)；[后续把主加护等级上限修正为 15、新附加档位用原始索引 0–2](https://github.com/BitterG/GBFR-PE-Patch-Tool/commit/3ac76f68398732fe470a3ea015de3b787ce072ef) | 本地已有存档预览、独立副本导出与文件回读，也另有游戏背包只读对照；尚无游戏载入该副本及实时写入验收。参见[本地实证记录](GAME_UPDATE_2.1.1_RESEARCH.md)。 |
| 金币、MSP 与 CP | [合入发布标签的 PR #45](https://github.com/BitterG/GBFR-PE-Patch-Tool/pull/45)：极沌空域 CP 未加载时仅该项显示暂不可用，金币、MSP 仍可读写；写后回读核对，空输入报错，显式零可写。作者报告的 Windows amd64 测试使用模拟数据，覆盖 CP 后续加载、金币/MSP 写入及输入边界；前端构建通过，全量 Go 测试仍有两项基线已失败的配装导入用例。 | 金币与 MSP 已在本机 2.1.1 原版钱包连续读取三次，与菜单余额核对，并点验正式按钮。没有独立非零 CP 的游戏面板对照，不能把不可用报成余额 0；三种货币均未实测写入。见[钱包实证](GAME_UPDATE_2.1.1_RESEARCH.md#钱包核对边界)。 |

[标签到上游 master](https://api.github.com/repos/BitterG/GBFR-PE-Patch-Tool/compare/v1.11.0...3e25b45b84fbed8bf0644a256316f07e3a380e7b)另有两条提交，涉及中英文 README 与工具版本号；没有额外的实时功能改动。本项目公开最新仍是 [v2.0.29](https://github.com/Whitelinker574/GBFR-PE-Patch-Tool/releases/tag/v2.0.29)，其中新版本游戏的支持仅为因子及祝福石离线炼成，不包含实时连接。

上游标签对照没有提供本项目镜头、音频、虚拟因子、空间移动或队友配装检测的 2.1.1 实机证据。上游修复列表用于确定验收优先级，不能替代本项目逐功能的行为检查、写后回读及停用恢复验收。此核对未运行上游安装包、未改本机游戏进程、未发布版本。

本项目后续单独取得的[2.1.1 PE 正对照与实机面板证据](GAME_UPDATE_2.1.1_RESEARCH.md#211-pe-正对照与本机角色面板)适用于本地只读队伍数据和当前角色属性面板，不改变本表中各项实时写入的验收状态。
