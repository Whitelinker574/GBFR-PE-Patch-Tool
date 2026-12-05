# 游戏 2.1.1 文件适配核对

- 来源：[Cygames 2.1.1 更新](https://relink-ragnarok.granbluefantasy.com/en/updates/433/) · [BitterG v1.11.0](https://github.com/BitterG/GBFR-PE-Patch-Tool/releases/tag/v1.11.0)。本机 2026-12-06 通过 Steam 更新到 App 881020 Build `26700131`，Depot 881021 manifest `6959275920470622326`。
- Steam EXE 文件版本 2.1.1，124,590,048 bytes，SHA-256 `05D5145ACE3A6F8CB42DFB2FF0FC83BA4607DD821BC5A701F4DEC124F5642F92`；原版 `data.i` 13,697,760 bytes，SHA-256 `0AB16F8F1C22560E34D76795D074CDDF237BD8E4A13D3EF723A9670D7A463D0B`。这对身份只用于离线文件部署，不用于运行时连接。
- 用 GBFRDataTools 2.0.0 分别提取 2.0.6、2.1.1 的 `system/table/`，递归比较同路径文件；各 2,120 份，952 份内容变化，没有新增或移除路径。

| 部署输入 | 2.1.1 文件证据 | 本轮状态 |
| --- | --- | --- |
| `item_pendulum.tbl`、`gacha_lot.tbl`、`gacha_rate_group.tbl`、`gacha.tbl`、`gem.tbl` | 5 份均与既有模板逐字节一致 | 仅因子和祝福石炼成；文件副本的部署、重开确认、恢复默认与中断回滚通过。未测游戏内产出 |
| `summon.tbl`、`summon_lot.tbl`、`reward_summon_lot.tbl` | 3 份均变化；召唤石参数和曲线也变化 | 不使用旧表部署 |
| `reward.tbl`、`reward_lot.tbl`、`endlessmode_package.tbl` | 3 份均变化 | 不使用旧表部署 |

2.1.1 只接受与原版索引匹配的干净安装，或以该索引为基线且清单和文件通过完整校验的部署。更新前的旧清单可在原版新索引上归档迁移；旧版本活动事务不能恢复到 2.1.1。

用本机原版文件重复验证：向 `GBFR_GAME_EXE_211_TEST`、`GBFR_DATA_INDEX_211_TEST`、`GBFR_TABLES_211_TEST` 分别传入 EXE、索引和解包表目录，再运行 `go test ./internal/backend -run '^TestNaturalDrop211' -count=1 -v`。测试不会写入游戏目录，也不会连接运行中的游戏。没有经 2.1.1 游戏生成的新存档样本，不应将此次文件适配描述为 2.1.1 存档或实时功能适配。
