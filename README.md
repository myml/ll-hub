# Linglong Hub

# ll-hub使用教程

每个用户都有单独的仓库，无需担心appid冲突。

上传时内容直接写入用户自己的 OSTree 仓库；后台任务定时扫描各仓库的 objects 目录，把内容相同（文件名为内容哈希）的对象合并成硬链接，从而在多个用户之间共享同一份磁盘数据。所有用户仓库需位于同一文件系统，硬链接才生效。

打开 https://hub-test.linyaps.org.cn 使用github登录

## 开发者使用ll-builder推送应用

开发者先登录平台创建一个token

```shell=bash
ll-builder repo add $github_username https://hub-test.linyaps.org.cn

export LINGLONG_USERNAME=$github_username
export LINGLONG_PASSWORD=$token
# ll-builder 1.14+ 使用 --repo-name/--repo-url
ll-builder push --repo-name $github_username --repo-url https://hub-test.linyaps.org.cn
```

## 用户使用ll-cli安装应用

用户只添加信任的开发者

```shell=bash
ll-cli repo add $github_username https://hub-test.linyaps.org.cn

ll-cli install xxx
```
