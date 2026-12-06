# 游戏 2.1.1 文件适配核对

- 来源：[Cygames 2.1.1 更新](https://relink-ragnarok.granbluefantasy.com/en/updates/433/) · [BitterG v1.11.0](https://github.com/BitterG/GBFR-PE-Patch-Tool/releases/tag/v1.11.0)。本机 2026-12-06 通过 Steam 更新到 App 881020 Build `26700131`，Depot 881021 manifest `6959275920470622326`。
- Steam EXE 文件版本 2.1.1，124,590,048 bytes，SHA-256 `05D5145ACE3A6F8CB42DFB2FF0FC83BA4607DD821BC5A701F4DEC124F5642F92`；原版 `data.i` 13,697,760 bytes，SHA-256 `0AB16F8F1C22560E34D76795D074CDDF237BD8E4A13D3EF723A9670D7A463D0B`。这对身份只用于离线文件部署，不用于运行时连接。
- 用 GBFRDataTools 2.0.0 分别提取 2.0.6、2.1.1 的 `system/table/`，递归比较同路径文件；各 2,120 份，952 份内容变化，没有新增或移除路径。

| 部署输入 | 2.1.1 文件证据 | 本轮状态 |
| --- | --- | --- |
| `item_pendulum.tbl`、`gacha_lot.tbl`、`gacha_rate_group.tbl`、`gacha.tbl`、`gem.tbl` | 5 份均与既有模板逐字节一致 | 仅因子和祝福石炼成；文件副本的部署、重开确认、恢复默认与中断回滚通过。未测游戏内产出 |
| `summon.tbl`、`summon_lot.tbl`、`reward_summon_lot.tbl` | 3 份均变化；新版召唤石主表每行 40 字节，主词池、装备附加池、类型仍在 +0、+8、+16 | 用新版表部署已核对的 157 个种类（144 个旧种类、13 个新增变体）；已经没有直接奖励引用的旧变体、未识别奖励池保留原样 |
| `reward.tbl`、`reward_lot.tbl`、`endlessmode_package.tbl` | 3 份均变化；奖励包每行 112 字节，包 ID 位于 +52，奖励引用仍在 +68 | 普通物品重新基于新版原表解析锻造师奖励池，不改其他池 |

2.1.1 只接受与原版索引匹配的干净安装，或以该索引为基线且清单和文件通过完整校验的部署。更新前的旧清单可在原版新索引上归档迁移；旧版本活动事务不能恢复到 2.1.1。

用本机原版文件重复验证：向 `GBFR_GAME_EXE_211_TEST`、`GBFR_DATA_INDEX_211_TEST`、`GBFR_TABLES_211_TEST` 分别传入 EXE、索引和解包表目录，再运行 `go test ./internal/backend -run '^TestNaturalDrop211' -count=1 -v`。测试不会写入游戏目录，也不会连接运行中的游戏。没有经 2.1.1 游戏生成的新存档样本，不应将此次文件适配描述为 2.1.1 存档或实时功能适配。

六张变更表用 `node tools/pack_natural_drop_tables_211.mjs <已解包的 system/table> <新的输出文件>` 生成独立内置包；生成器和应用均逐表校验 SHA-256。副本测试覆盖四类内容在同一事务部署、复开和恢复。没有验证游戏内奖励产出。

13 个新增召唤石的名字由 `summon.tbl` +20 对接 `summon_param.tbl` +52 的键，名称 +56 匹配原版 `text/{cs,en}/text_sum.msg`。它们共享装备加成池 `0x379BF87A`；11 个加成的名字由 `summon_base_param.tbl` +40 的键和 +44 的名称匹配 `text/{cs,en}/text_limit_bonus.msg`。离线改表只复制原版词池并调整权重，不构造或重编码新版召唤石的存档数据。

## 新版召唤石的存档预览

- 离线召唤石、配装和存档对比复用已核对的名字，并保留种类、词条、原始档位和 SlotID。未核对到实际加成的记录不参加装备加成数值汇总，也不会显示为零加成。
- 分享导入先按全部字段匹配背包里的已有实例。目标缺少相同的新版记录时，只禁用召唤石导入范围，其他可用范围仍可继续；不会自动构造或转换新版记录。
- 测试使用旧版真实存档的隔离副本及合成新版标识，核对原样预览、分享匹配、缺少目标实例提示和写入拒绝后的字节一致性。其通过不构成 2.1.1 存档写入验证；本机 2.1.1 新写出的是设置文件，角色存档仍为更新前版本。

有新的角色存档副本时，设置 `GBFR_SAVE_COMPAT_PROBE` 指向副本，再运行 `go test ./internal/backend -run '^TestGBFRSaveCompatibilityProbe$' -count=1 -v`。第一步只读解析槽位和配装，并在内存副本上验证无修改时校验和能否重现；不会向磁盘写入存档。该结果不能代替样本的游戏版本来源、写入回读或游戏实测。
