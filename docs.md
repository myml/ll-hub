开发一个类似docker hub系统，开发者可以登录后上传玲珑应用的tar文件，应用会在首页展示并可以筛选搜索。

后端使用go+gin+gorm/gen，接口包含：oauth2登录相关、应用上传（允许多版本共存）、应用删除（单次删除某个版本），token管理。

前端不使用任何框架，页面包含：应用上传、token管理、应用管理。

## 登录

支持使用github oauth2登录，首次登录为用户设置和github相同的用户名和昵称，用户名作为唯一ID，如果用户更改了github的用户名，本系统不会跟随更改，如果不同的github账户的用户名重复，需要报错。

## 仓库

系统会为每个注册的用户创建一个ostree archive mode仓库作为dev ostree仓库，通过/repos/username路由可以访问，为了能共享存储，所有应该都会存放在global ostree仓库，然后再使用pull-local复制到dev ostree（会自动使用硬链接）。为了避免冲突，global ostree的ref会比dev ostree添加用户名作为前缀。

## 上传

支持上传最大2G的tar.xz文件，上传之后会解压并提取info.json文件，该文件格式如下

{
  "schema_version": "1.0",
  "id": "org.deepin.base",
  "arch": ["x86_64"],
  "base": "org.deepin.foundation/20.0.2",
  "description": "deepin base environment.\n",
  "kind": "runtime",
  "module": "binary",
  "name": "deepin-foundation",
  "overlayfs": {},
  "permissions": {},
  "runtime": "latest",
  "size": 413747564,
  "version": "23.1.0.3",
  "channel": "main"
}

首先将tar包推送到global ostree仓库，ref 使用开发者用户名加info.json中的信息生成，格式为username/channel/id/version/arch[0]/module，获取到commit id。

然后再使用pull-local从global ostree仓库复制commit到开发者个人仓库，这时应该去掉用户名前缀，ref为channel/id/version/arch[0]/module。

info.json的信息会被存放到apps表，并且会自动生成一个id，同时保存commit id。

## 删除

删除会同时从global ostree仓库和dev ostree仓库删除对应的ref，然后再使用gorm的软删除操作（不要硬删除）

## token管理

token用于开发者在CICD流程自动化上传应用，删除应用，用户可以登录后管理token，创建token时默认只有上传权限，没有删除权限。