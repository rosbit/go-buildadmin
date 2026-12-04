-- 000003_custom：当前运行环境的配置态固化（由 compose 库导出，2026-12-04）
-- 内容：demo_note 业务表 DDL + 备忘录管理菜单/权限节点 + crud_log 生成记录
-- id 交给自增、pid 用 LAST_INSERT_ID() 变量维持层级，可在任意干净库重放

CREATE TABLE IF NOT EXISTS `__PREFIX__demo_note` (
  `id` int unsigned NOT NULL AUTO_INCREMENT,
  `title` varchar(100) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '标题',
  `content` text CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci COMMENT '内容',
  `status` tinyint(1) NOT NULL DEFAULT '0' COMMENT '状态:0=隐藏,1=显示',
  `weigh` int NOT NULL DEFAULT '0' COMMENT '排序',
  `create_time` int DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci ROW_FORMAT=DYNAMIC COMMENT='备忘录表'
;

INSERT INTO `__PREFIX__admin_rule` (`pid`,`type`,`title`,`name`,`path`,`status`,`weigh`,`create_time`,`update_time`) VALUES (0,'menu_dir','demo','demo','demo',1,0,UNIX_TIMESTAMP(),UNIX_TIMESTAMP());
SET @demo_dir := LAST_INSERT_ID();
INSERT INTO `__PREFIX__admin_rule` (`pid`,`type`,`title`,`name`,`path`,`menu_type`,`keepalive`,`component`,`status`,`weigh`,`create_time`,`update_time`) VALUES (@demo_dir,'menu','备忘录管理','demo/demonote','demo/demonote','tab',1,'/src/views/backend/demo/demonote/index.vue',1,0,UNIX_TIMESTAMP(),UNIX_TIMESTAMP());
SET @demo_menu := LAST_INSERT_ID();
INSERT INTO `__PREFIX__admin_rule` (`pid`,`type`,`title`,`name`,`status`,`weigh`,`create_time`,`update_time`) VALUES (@demo_menu,'button','查看','demo/demonote/index',1,0,UNIX_TIMESTAMP(),UNIX_TIMESTAMP());
INSERT INTO `__PREFIX__admin_rule` (`pid`,`type`,`title`,`name`,`status`,`weigh`,`create_time`,`update_time`) VALUES (@demo_menu,'button','添加','demo/demonote/add',1,0,UNIX_TIMESTAMP(),UNIX_TIMESTAMP());
INSERT INTO `__PREFIX__admin_rule` (`pid`,`type`,`title`,`name`,`status`,`weigh`,`create_time`,`update_time`) VALUES (@demo_menu,'button','编辑','demo/demonote/edit',1,0,UNIX_TIMESTAMP(),UNIX_TIMESTAMP());
INSERT INTO `__PREFIX__admin_rule` (`pid`,`type`,`title`,`name`,`status`,`weigh`,`create_time`,`update_time`) VALUES (@demo_menu,'button','删除','demo/demonote/del',1,0,UNIX_TIMESTAMP(),UNIX_TIMESTAMP());
INSERT INTO `__PREFIX__admin_rule` (`pid`,`type`,`title`,`name`,`status`,`weigh`,`create_time`,`update_time`) VALUES (@demo_menu,'button','快速排序','demo/demonote/sortable',1,0,UNIX_TIMESTAMP(),UNIX_TIMESTAMP());

INSERT INTO `__PREFIX__crud_log` (`table_name`,`comment`,`table`,`fields`,`sync`,`status`,`connection`,`create_time`) VALUES ('demo_note','备忘录表','{"type":"create","table":{"name":"demo_note","comment":"备忘录表","quickSearchField":["title"],"formFields":["title","content","status"],"columnFields":["id","title","status","weigh","create_time"],"defaultSortField":"","defaultSortType":"","rebuild":"Yes","webViewsDir":"demo/DemoNote","designChange":null},"fields":[{"name":"id","title":"","type":"int","dataType":"int unsigned","length":0,"precision":0,"scale":0,"default":null,"defaultType":"","null":false,"primaryKey":true,"unsigned":true,"autoIncrement":true,"comment":"","designType":"pk","table":null,"form":null},{"name":"title","title":"","type":"varchar","dataType":"varchar(100)","length":100,"precision":0,"scale":0,"default":null,"defaultType":"","null":false,"primaryKey":false,"unsigned":false,"autoIncrement":false,"comment":"标题","designType":"string","table":null,"form":null},{"name":"content","title":"","type":"text","dataType":"text","length":0,"precision":0,"scale":0,"default":null,"defaultType":"","null":true,"primaryKey":false,"unsigned":false,"autoIncrement":false,"comment":"内容","designType":"textarea","table":null,"form":null},{"name":"status","title":"","type":"tinyint","dataType":"tinyint(1)","length":1,"precision":0,"scale":0,"default":null,"defaultType":"","null":false,"primaryKey":false,"unsigned":false,"autoIncrement":false,"comment":"状态:0=隐藏,1=显示","designType":"switch","table":null,"form":null},{"name":"weigh","title":"","type":"int","dataType":"int","length":0,"precision":0,"scale":0,"default":null,"defaultType":"","null":false,"primaryKey":false,"unsigned":false,"autoIncrement":false,"comment":"排序","designType":"weigh","table":null,"form":null},{"name":"create_time","title":"","type":"int","dataType":"int unsigned","length":0,"precision":0,"scale":0,"default":null,"defaultType":"","null":true,"primaryKey":false,"unsigned":false,"autoIncrement":false,"comment":"创建时间","designType":"timestamp","table":null,"form":null}]}','{"controller_path":"demo/Demonote","table":"demo_note","search_fields":["title"],"order_by":"id DESC","hidden_fields":[],"select_fields":null}',0,'success','',UNIX_TIMESTAMP());
