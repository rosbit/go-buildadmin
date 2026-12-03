-- go-buildadmin 初始表结构（对齐 BuildAdmin v2.3.9 的 install + version200/206/222 终态）
-- 表前缀使用 __PREFIX__ 占位符，由 cmd/migrate 按 database.prefix 替换。
-- 说明：test_build 示例表不移植（见 PLAN.md）。

CREATE TABLE IF NOT EXISTS `__PREFIX__admin` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `username` varchar(20) NOT NULL DEFAULT '' COMMENT '用户名',
  `nickname` varchar(50) NOT NULL DEFAULT '' COMMENT '昵称',
  `avatar` varchar(255) NOT NULL DEFAULT '' COMMENT '头像',
  `email` varchar(50) NOT NULL DEFAULT '' COMMENT '邮箱',
  `mobile` varchar(11) NOT NULL DEFAULT '' COMMENT '手机',
  `login_failure` tinyint UNSIGNED NOT NULL DEFAULT 0 COMMENT '登录失败次数',
  `last_login_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '上次登录时间',
  `last_login_ip` varchar(50) NOT NULL DEFAULT '' COMMENT '上次登录IP',
  `password` varchar(255) NOT NULL DEFAULT '' COMMENT '密码',
  `salt` varchar(30) NOT NULL DEFAULT '' COMMENT '密码盐（废弃待删）',
  `motto` varchar(255) NOT NULL DEFAULT '' COMMENT '签名',
  `status` varchar(30) NOT NULL DEFAULT '' COMMENT '状态:enable=启用,disable=禁用',
  `update_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '更新时间',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY (`username`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='管理员表';

CREATE TABLE IF NOT EXISTS `__PREFIX__admin_group` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `pid` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '上级分组',
  `name` varchar(100) NOT NULL DEFAULT '' COMMENT '组名',
  `rules` text NULL DEFAULT NULL COMMENT '权限规则ID',
  `status` tinyint UNSIGNED NOT NULL DEFAULT 1 COMMENT '状态:0=禁用,1=启用',
  `update_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '更新时间',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='管理分组表';

CREATE TABLE IF NOT EXISTS `__PREFIX__admin_group_access` (
  `uid` int UNSIGNED NOT NULL COMMENT '管理员ID',
  `group_id` int UNSIGNED NOT NULL COMMENT '分组ID',
  KEY (`uid`),
  KEY (`group_id`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='管理分组映射表';

CREATE TABLE IF NOT EXISTS `__PREFIX__admin_log` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `admin_id` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '管理员ID',
  `username` varchar(20) NOT NULL DEFAULT '' COMMENT '管理员用户名',
  `url` varchar(1500) NOT NULL DEFAULT '' COMMENT '操作Url',
  `title` varchar(100) NOT NULL DEFAULT '' COMMENT '日志标题',
  `data` longtext NULL DEFAULT NULL COMMENT '请求数据',
  `ip` varchar(50) NOT NULL DEFAULT '' COMMENT 'IP',
  `useragent` varchar(255) NOT NULL DEFAULT '' COMMENT 'User-Agent',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='管理员日志表';

CREATE TABLE IF NOT EXISTS `__PREFIX__admin_rule` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `pid` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '上级菜单',
  `type` enum('menu_dir','menu','button') NOT NULL DEFAULT 'menu' COMMENT '类型:menu_dir=菜单目录,menu=菜单项,button=页面按钮',
  `title` varchar(50) NOT NULL DEFAULT '' COMMENT '标题',
  `name` varchar(50) NOT NULL DEFAULT '' COMMENT '规则名称',
  `path` varchar(100) NOT NULL DEFAULT '' COMMENT '路由路径',
  `icon` varchar(50) NOT NULL DEFAULT '' COMMENT '图标',
  `menu_type` enum('tab','link','iframe') NULL DEFAULT NULL COMMENT '菜单类型:tab=选项卡,link=链接,iframe=Iframe',
  `url` varchar(255) NOT NULL DEFAULT '' COMMENT 'Url',
  `component` varchar(100) NOT NULL DEFAULT '' COMMENT '组件路径',
  `keepalive` tinyint UNSIGNED NOT NULL DEFAULT 0 COMMENT '缓存:0=关闭,1=开启',
  `extend` enum('none','add_rules_only','add_menu_only') NOT NULL DEFAULT 'none' COMMENT '扩展属性',
  `remark` varchar(255) NOT NULL DEFAULT '' COMMENT '备注',
  `weigh` int NOT NULL DEFAULT 0 COMMENT '权重',
  `status` tinyint UNSIGNED NOT NULL DEFAULT 1 COMMENT '状态:0=禁用,1=启用',
  `update_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '更新时间',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`),
  KEY (`pid`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='菜单和权限规则表';

CREATE TABLE IF NOT EXISTS `__PREFIX__area` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `pid` int UNSIGNED NULL DEFAULT NULL COMMENT '父id',
  `shortname` varchar(100) NULL DEFAULT NULL COMMENT '简称',
  `name` varchar(100) NULL DEFAULT NULL COMMENT '名称',
  `mergename` varchar(255) NULL DEFAULT NULL COMMENT '全称',
  `level` tinyint UNSIGNED NULL DEFAULT NULL COMMENT '层级:1=省,2=市,3=区/县',
  `pinyin` varchar(100) NULL DEFAULT NULL COMMENT '拼音',
  `code` varchar(100) NULL DEFAULT NULL COMMENT '长途区号',
  `zip` varchar(100) NULL DEFAULT NULL COMMENT '邮编',
  `first` varchar(50) NULL DEFAULT NULL COMMENT '首字母',
  `lng` varchar(50) NULL DEFAULT NULL COMMENT '经度',
  `lat` varchar(50) NULL DEFAULT NULL COMMENT '纬度',
  PRIMARY KEY (`id`),
  KEY (`pid`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='省份地区表';

CREATE TABLE IF NOT EXISTS `__PREFIX__attachment` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `topic` varchar(20) NOT NULL DEFAULT '' COMMENT '细目',
  `admin_id` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '上传管理员ID',
  `user_id` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '上传用户ID',
  `url` varchar(255) NOT NULL DEFAULT '' COMMENT '物理路径',
  `width` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '宽度',
  `height` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '高度',
  `name` varchar(120) NOT NULL DEFAULT '' COMMENT '原始名称',
  `size` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '大小',
  `mimetype` varchar(100) NOT NULL DEFAULT '' COMMENT 'mime类型',
  `quote` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '上传(引用)次数',
  `storage` varchar(50) NOT NULL DEFAULT '' COMMENT '存储方式',
  `sha1` varchar(40) NOT NULL DEFAULT '' COMMENT 'sha1编码',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  `last_upload_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '最后上传时间',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='附件表';

CREATE TABLE IF NOT EXISTS `__PREFIX__captcha` (
  `key` varchar(32) NOT NULL DEFAULT '' COMMENT '验证码Key',
  `code` varchar(32) NOT NULL DEFAULT '' COMMENT '验证码(加密后)',
  `captcha` text NULL DEFAULT NULL COMMENT '验证码数据',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  `expire_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '过期时间',
  PRIMARY KEY (`key`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='验证码表';

CREATE TABLE IF NOT EXISTS `__PREFIX__config` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `name` varchar(30) NOT NULL DEFAULT '' COMMENT '变量名',
  `group` varchar(30) NOT NULL DEFAULT '' COMMENT '分组',
  `title` varchar(50) NOT NULL DEFAULT '' COMMENT '变量标题',
  `tip` varchar(100) NOT NULL DEFAULT '' COMMENT '变量描述',
  `type` varchar(30) NOT NULL DEFAULT '' COMMENT '变量输入组件类型',
  `value` longtext NULL DEFAULT NULL COMMENT '变量值',
  `content` longtext NULL DEFAULT NULL COMMENT '字典数据',
  `rule` varchar(100) NOT NULL DEFAULT '' COMMENT '验证规则',
  `extend` varchar(255) NOT NULL DEFAULT '' COMMENT '扩展属性',
  `allow_del` tinyint UNSIGNED NOT NULL DEFAULT 0 COMMENT '允许删除:0=否,1=是',
  `weigh` int NOT NULL DEFAULT 0 COMMENT '权重',
  PRIMARY KEY (`id`),
  UNIQUE KEY (`name`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='系统配置';

CREATE TABLE IF NOT EXISTS `__PREFIX__security_data_recycle` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `name` varchar(50) NOT NULL DEFAULT '' COMMENT '规则名称',
  `controller` varchar(100) NOT NULL DEFAULT '' COMMENT '控制器',
  `controller_as` varchar(100) NOT NULL DEFAULT '' COMMENT '控制器别名',
  `data_table` varchar(100) NOT NULL DEFAULT '' COMMENT '对应数据表',
  `connection` varchar(100) NOT NULL DEFAULT '' COMMENT '数据库连接配置标识',
  `primary_key` varchar(50) NOT NULL DEFAULT '' COMMENT '数据表主键',
  `status` tinyint UNSIGNED NOT NULL DEFAULT 1 COMMENT '状态:0=禁用,1=启用',
  `update_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '更新时间',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='回收规则表';

CREATE TABLE IF NOT EXISTS `__PREFIX__security_data_recycle_log` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `admin_id` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '操作管理员',
  `recycle_id` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '回收规则ID',
  `data` text NULL DEFAULT NULL COMMENT '回收的数据',
  `data_table` varchar(100) NOT NULL DEFAULT '' COMMENT '数据表',
  `connection` varchar(100) NOT NULL DEFAULT '' COMMENT '数据库连接配置标识',
  `primary_key` varchar(50) NOT NULL DEFAULT '' COMMENT '数据表主键',
  `is_restore` tinyint UNSIGNED NOT NULL DEFAULT 0 COMMENT '是否已还原:0=否,1=是',
  `ip` varchar(50) NOT NULL DEFAULT '' COMMENT '操作者IP',
  `useragent` varchar(255) NOT NULL DEFAULT '' COMMENT 'User-Agent',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='数据回收记录表';

CREATE TABLE IF NOT EXISTS `__PREFIX__security_sensitive_data` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `name` varchar(50) NOT NULL DEFAULT '' COMMENT '规则名称',
  `controller` varchar(100) NOT NULL DEFAULT '' COMMENT '控制器',
  `controller_as` varchar(100) NOT NULL DEFAULT '' COMMENT '控制器别名',
  `data_table` varchar(100) NOT NULL DEFAULT '' COMMENT '对应数据表',
  `connection` varchar(100) NOT NULL DEFAULT '' COMMENT '数据库连接配置标识',
  `primary_key` varchar(50) NOT NULL DEFAULT '' COMMENT '数据表主键',
  `data_fields` text NULL DEFAULT NULL COMMENT '敏感数据字段',
  `status` tinyint UNSIGNED NOT NULL DEFAULT 1 COMMENT '状态:0=禁用,1=启用',
  `update_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '更新时间',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='敏感数据规则表';

CREATE TABLE IF NOT EXISTS `__PREFIX__security_sensitive_data_log` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `admin_id` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '操作管理员',
  `sensitive_id` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '敏感数据规则ID',
  `data_table` varchar(100) NOT NULL DEFAULT '' COMMENT '数据表',
  `connection` varchar(100) NOT NULL DEFAULT '' COMMENT '数据库连接配置标识',
  `primary_key` varchar(50) NOT NULL DEFAULT '' COMMENT '数据表主键',
  `data_field` varchar(50) NOT NULL DEFAULT '' COMMENT '被修改字段',
  `data_comment` varchar(50) NOT NULL DEFAULT '' COMMENT '被修改项',
  `id_value` int NOT NULL DEFAULT 0 COMMENT '被修改项主键值',
  `before` text NULL DEFAULT NULL COMMENT '修改前',
  `after` text NULL DEFAULT NULL COMMENT '修改后',
  `ip` varchar(50) NOT NULL DEFAULT '' COMMENT '操作者IP',
  `useragent` varchar(255) NOT NULL DEFAULT '' COMMENT 'User-Agent',
  `is_rollback` tinyint UNSIGNED NOT NULL DEFAULT 0 COMMENT '是否已回滚:0=否,1=是',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='敏感数据修改记录';

CREATE TABLE IF NOT EXISTS `__PREFIX__token` (
  `token` varchar(50) NOT NULL DEFAULT '' COMMENT 'Token',
  `type` varchar(15) NOT NULL DEFAULT '' COMMENT '类型',
  `user_id` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '用户ID',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  `expire_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '过期时间',
  PRIMARY KEY (`token`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='用户Token表';

CREATE TABLE IF NOT EXISTS `__PREFIX__user` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `group_id` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '分组ID',
  `username` varchar(32) NOT NULL DEFAULT '' COMMENT '用户名',
  `nickname` varchar(50) NOT NULL DEFAULT '' COMMENT '昵称',
  `email` varchar(50) NOT NULL DEFAULT '' COMMENT '邮箱',
  `mobile` varchar(11) NOT NULL DEFAULT '' COMMENT '手机',
  `avatar` varchar(255) NOT NULL DEFAULT '' COMMENT '头像',
  `gender` tinyint UNSIGNED NOT NULL DEFAULT 0 COMMENT '性别:0=未知,1=男,2=女',
  `birthday` date NULL DEFAULT NULL COMMENT '生日',
  `money` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '余额',
  `score` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '积分',
  `last_login_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '上次登录时间',
  `last_login_ip` varchar(50) NOT NULL DEFAULT '' COMMENT '上次登录IP',
  `login_failure` tinyint UNSIGNED NOT NULL DEFAULT 0 COMMENT '登录失败次数',
  `join_ip` varchar(50) NOT NULL DEFAULT '' COMMENT '加入IP',
  `join_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '加入时间',
  `motto` varchar(255) NOT NULL DEFAULT '' COMMENT '签名',
  `password` varchar(255) NOT NULL DEFAULT '' COMMENT '密码',
  `salt` varchar(30) NOT NULL DEFAULT '' COMMENT '密码盐（废弃待删）',
  `status` varchar(30) NOT NULL DEFAULT '' COMMENT '状态:enable=启用,disable=禁用',
  `update_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '更新时间',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY (`username`),
  UNIQUE KEY (`email`),
  UNIQUE KEY (`mobile`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='会员表';

CREATE TABLE IF NOT EXISTS `__PREFIX__user_group` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `name` varchar(50) NOT NULL DEFAULT '' COMMENT '组名',
  `rules` text NULL DEFAULT NULL COMMENT '权限节点',
  `status` tinyint UNSIGNED NOT NULL DEFAULT 1 COMMENT '状态:0=禁用,1=启用',
  `update_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '更新时间',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='会员组表';

CREATE TABLE IF NOT EXISTS `__PREFIX__user_money_log` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `user_id` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '会员ID',
  `money` int NOT NULL DEFAULT 0 COMMENT '变更余额',
  `before` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '变更前余额',
  `after` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '变更后余额',
  `memo` varchar(255) NOT NULL DEFAULT '' COMMENT '备注',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='会员余额变动表';

CREATE TABLE IF NOT EXISTS `__PREFIX__user_rule` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `pid` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '上级菜单',
  `type` enum('route','menu_dir','menu','nav_user_menu','nav','button') NOT NULL DEFAULT 'menu' COMMENT '类型',
  `title` varchar(50) NOT NULL DEFAULT '' COMMENT '标题',
  `name` varchar(50) NOT NULL DEFAULT '' COMMENT '规则名称',
  `path` varchar(100) NOT NULL DEFAULT '' COMMENT '路由路径',
  `icon` varchar(50) NOT NULL DEFAULT '' COMMENT '图标',
  `menu_type` enum('tab','link','iframe') NOT NULL DEFAULT 'tab' COMMENT '菜单类型',
  `url` varchar(255) NOT NULL DEFAULT '' COMMENT 'Url',
  `component` varchar(100) NOT NULL DEFAULT '' COMMENT '组件路径',
  `no_login_valid` tinyint UNSIGNED NOT NULL DEFAULT 0 COMMENT '未登录有效:0=否,1=是',
  `extend` enum('none','add_rules_only','add_menu_only') NOT NULL DEFAULT 'none' COMMENT '扩展属性',
  `remark` varchar(255) NOT NULL DEFAULT '' COMMENT '备注',
  `weigh` int NOT NULL DEFAULT 0 COMMENT '权重',
  `status` tinyint UNSIGNED NOT NULL DEFAULT 1 COMMENT '状态:0=禁用,1=启用',
  `update_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '更新时间',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`),
  KEY (`pid`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='会员菜单权限规则表';

CREATE TABLE IF NOT EXISTS `__PREFIX__user_score_log` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `user_id` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '会员ID',
  `score` int NOT NULL DEFAULT 0 COMMENT '变更积分',
  `before` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '变更前积分',
  `after` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '变更后积分',
  `memo` varchar(255) NOT NULL DEFAULT '' COMMENT '备注',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='会员积分变动表';

CREATE TABLE IF NOT EXISTS `__PREFIX__crud_log` (
  `id` int UNSIGNED NOT NULL AUTO_INCREMENT COMMENT 'ID',
  `table_name` varchar(200) NOT NULL DEFAULT '' COMMENT '数据表名',
  `comment` varchar(255) NOT NULL DEFAULT '' COMMENT '注释',
  `table` text NULL DEFAULT NULL COMMENT '数据表数据',
  `fields` text NULL DEFAULT NULL COMMENT '字段数据',
  `sync` int UNSIGNED NOT NULL DEFAULT 0 COMMENT '同步记录',
  `status` enum('delete','success','error','start') NOT NULL DEFAULT 'start' COMMENT '状态:delete=已删除,success=成功,error=失败,start=生成中',
  `connection` varchar(100) NOT NULL DEFAULT '' COMMENT '数据库连接配置标识',
  `create_time` bigint UNSIGNED NULL DEFAULT NULL COMMENT '创建时间',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB ROW_FORMAT=DYNAMIC DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='CRUD记录表';
