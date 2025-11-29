import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as lambda from 'aws-cdk-lib/aws-lambda';
import * as apigw from 'aws-cdk-lib/aws-apigateway';
import * as dynamodb from 'aws-cdk-lib/aws-dynamodb';
import * as path from 'path';

export class TradeStack extends cdk.Stack {
  constructor(scope: Construct, id: string, props?: cdk.StackProps) {
    super(scope, id, props);

    // DynamoDB table for trades
    const table = new dynamodb.Table(this, 'TradeTable', {
      partitionKey: { name: 'TradeID', type: dynamodb.AttributeType.STRING },
      billingMode: dynamodb.BillingMode.PAY_PER_REQUEST,
      removalPolicy: cdk.RemovalPolicy.RETAIN,
    });

    // Lambda function (Go binary must be built before deploying)
    // Build the Go binary: GOOS=linux GOARCH=amd64 go build -o main main.go
    const fn = new lambda.Function(this, 'TradeFunction', {
      runtime: lambda.Runtime.GO_1_X,
      handler: 'main',
      // Asset points to repository root; exclude build and CDK output folders to avoid recursion
      code: lambda.Code.fromAsset(path.join(__dirname, '..'), {
        exclude: [
          'cdk.out',
          'node_modules',
          '.git',
          '.aws-sam',
          'dist',
          '*.log',
          '*.tgz',
          '*.zip',
        ],
      }),
      timeout: cdk.Duration.seconds(15),
      environment: {
        DDB_TABLE: table.tableName,
      },
    });

    // Grant lambda permissions to write to the table
    table.grantReadWriteData(fn);

    // API Gateway REST API with /webhook POST
    const api = new apigw.LambdaRestApi(this, 'WebhookApi', {
      handler: fn,
      proxy: false,
      defaultCorsPreflightOptions: {
        allowOrigins: apigw.Cors.ALL_ORIGINS,
        allowMethods: apigw.Cors.ALL_METHODS,
      },
    });
    const webhook = api.root.addResource('webhook');
    webhook.addMethod('POST');

    new cdk.CfnOutput(this, 'WebhookUrl', { value: api.urlForPath('/webhook') });
  }
}
