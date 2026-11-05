开发一个类似docker hub系统，开发者可以登录后上传玲珑应用的tar文件，应用会在首页展示并可以筛选搜索。

后端使用go+gin+gorm/gen，接口包含：oauth2登录相关、应用上传（允许多版本共存）、应用删除（单次删除某个版本），token管理。

前端不使用任何框架，页面包含：应用上传、token管理、我的应用。

## 登录

支持使用github oauth2登录，首次登录为用户设置和github相同的用户名和昵称，用户名作为唯一ID，如果用户更改了github的用户名，本系统不会跟随更改，如果不同的github账户的用户名重复，需要报错。

## 仓库

系统会为每个注册的用户创建一个 OSTree archive mode 仓库，通过 /repos/username 路由可以访问。上传时直接把内容 commit 到用户自己的仓库，不再维护全局父仓库，也不使用 pull-local 复制对象。

为了节省磁盘，后台任务会定时（默认每 10 分钟）扫描所有用户仓库的 objects 目录。OSTree 对象以内容哈希命名且不可变，因此不同仓库中的同名对象内容必然相同，扫描任务会把它们合并成硬链接，让多个仓库共享同一份磁盘数据。删除版本时只会删掉本仓库的引用和对象目录项，其他仓库共享的数据仍然保留。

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

解压后直接 commit 到开发者自己的仓库，ref 使用 info.json 中的信息生成，格式为channel/id/version/arch[0]/module，获取到 commit id。同版本重复上传会在 commit 之前被拒绝。

info.json的信息会被存放到apps表，并且会自动生成一个id，同时保存commit id。

## 删除

删除会从用户仓库删除对应的ref并刷新summary，然后删除数据库记录，并异步 prune 本仓库中不再被引用的对象。

## token管理

token用于开发者在CICD流程自动化上传应用，删除应用，用户可以登录后管理token，创建token时默认只有上传权限，没有删除权限。