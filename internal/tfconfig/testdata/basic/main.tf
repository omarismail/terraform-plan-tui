# The root wiring: locals chain, data source, resources, module call.
locals {
  name_prefix = "${var.app_name}-${var.region}"
  full_name   = "${local.name_prefix}-svc"
  tags = {
    app  = var.app_name
    tier = "web"
  }
  ignored_roots = "${path.module}-${terraform.workspace}"
}

data "aws_ami" "ubuntu" {
  most_recent = true

  filter {
    name   = "name"
    values = [local.full_name]
  }
}

resource "aws_instance" "web" {
  count         = var.port > 0 ? 2 : 1
  ami           = data.aws_ami.ubuntu.id
  instance_type = "t3.micro"
  tags          = local.tags

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_eip" "ip" {
  for_each = toset(["a", "b"])
  instance = aws_instance.web[count.index].id
  # aws_s3_bucket.missing is not defined anywhere: the reference is dropped.
  tags = {
    bucket = aws_s3_bucket.missing.arn
  }
}

module "dns" {
  source = "./modules/dns"
  name   = local.full_name
  target = aws_eip.ip["a"].public_ip
  zone   = var.region
}
