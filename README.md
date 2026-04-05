# Linglong Hub

# ll-hub使用教程

每个用户都有单独的仓库，无需担心appid冲突。

打开 https://hub-test.linyaps.org.cn 使用github登录

## 开发者使用ll-builder推送应用

开发者先登录平台创建一个token

```shell=bash
ll-builder repo add $github_username https://hub-test.linyaps.org.cn

export LINGLONG_USERNAME=$github_username
export LINGLONG_PASSWORD=$token
ll-builder push --repo $github_username
```

## 用户使用ll-cli安装应用

用户只添加信任的开发者

```shell=bash
ll-cli repo add $github_username https://hub-test.linyaps.org.cn

ll-cli install xxx
```
